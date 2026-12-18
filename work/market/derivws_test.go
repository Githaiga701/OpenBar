package market

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeDeriv is a Deriv socket: answer is given each request and returns
// the messages to send back. reqs are the requests, in order.
type fakeDeriv struct {
	t      *testing.T
	answer func(req map[string]any) []any
	mu     sync.Mutex
	reqs   []map[string]any
}

func (f *fakeDeriv) start() (Deriv, func()) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var req map[string]any
			if json.Unmarshal(data, &req) != nil {
				f.t.Errorf("bad request %s", data)
				return
			}
			f.mu.Lock()
			f.reqs = append(f.reqs, req)
			f.mu.Unlock()
			for _, m := range f.answer(req) {
				b, _ := json.Marshal(m)
				if conn.Write(ctx, websocket.MessageText, b) != nil {
					return
				}
			}
		}
	}))
	return Deriv{HTTP: srv.Client(), URL: "ws" + strings.TrimPrefix(srv.URL, "http")}, srv.Close
}

func (f *fakeDeriv) requests() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.reqs...)
}

func candlesOf(epochs ...int64) []map[string]any {
	var out []map[string]any
	for _, e := range epochs {
		out = append(out, map[string]any{"epoch": e, "open": 100.5, "high": 102, "low": 99, "close": 101.25})
	}
	return out
}

func TestDerivKlinesAsksForCandles(t *testing.T) {
	f := &fakeDeriv{t: t, answer: func(req map[string]any) []any {
		return []any{map[string]any{"msg_type": "candles", "req_id": req["req_id"], "candles": candlesOf(1_700_000_000, 1_700_000_300, 1_700_000_600)}}
	}}
	d, stop := f.start()
	defer stop()
	end := int64(1_700_000_300_000)
	bars, err := d.Klines(context.Background(), "Deriv:R_75", "5m", end, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 2 || bars[0].T != 1_700_000_000_000 || bars[1].T != end || bars[1].C != 101.25 || bars[1].V != 0 {
		t.Fatalf("bars %+v", bars)
	}
	req := f.requests()[0]
	if req["ticks_history"] != "R_75" || req["style"] != "candles" || req["granularity"] != 300.0 || req["end"] != "1700000300" || req["count"] != 10.0 {
		t.Fatalf("request %v", req)
	}
}

func TestDerivWeeksAreMadeOfDays(t *testing.T) {
	monday := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC).Unix()
	var days []int64
	for i := range int64(14) {
		days = append(days, monday+i*86400)
	}
	f := &fakeDeriv{t: t, answer: func(req map[string]any) []any {
		if req["granularity"] != 86400.0 {
			t.Errorf("weeks asked as %v", req["granularity"])
		}
		return []any{map[string]any{"msg_type": "candles", "candles": candlesOf(days...)}}
	}}
	d, stop := f.start()
	defer stop()
	bars, err := d.Klines(context.Background(), "Deriv:R_75", "1w", 0, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(bars) != 2 || bars[0].T != monday*1000 || bars[1].T != (monday+7*86400)*1000 {
		t.Fatalf("weeks %+v", bars)
	}
}

func TestDerivStreamClosesABarOnTheNextOne(t *testing.T) {
	f := &fakeDeriv{t: t, answer: func(req map[string]any) []any {
		if req["subscribe"] == nil {
			return nil // the pings
		}
		return []any{
			map[string]any{"msg_type": "candles", "candles": candlesOf(1_700_000_000)},
			// The updates carry their prices as strings.
			map[string]any{"msg_type": "ohlc", "ohlc": map[string]any{"open_time": 1_700_000_000, "epoch": 1_700_000_030, "open": "100.5", "high": "103", "low": "99", "close": "102.5"}},
			map[string]any{"msg_type": "ohlc", "ohlc": map[string]any{"open_time": 1_700_000_060, "epoch": 1_700_000_061, "open": "102.5", "high": "102.5", "low": "102", "close": "102"}},
		}
	}}
	d, stop := f.start()
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type update struct {
		b      Bar
		closed bool
	}
	got := make(chan update, 10)
	go d.Stream(ctx, "Deriv:R_75", "1m", func(b Bar, closed bool, _ int64) { got <- update{b, closed} })
	var all []update
	for len(all) < 4 {
		select {
		case u := <-got:
			all = append(all, u)
		case <-time.After(5 * time.Second):
			t.Fatalf("only %+v", all)
		}
	}
	if all[1].b.H != 103 || all[1].closed || !all[2].closed || all[2].b.C != 102.5 || all[3].b.T != 1_700_000_060_000 || all[3].closed {
		t.Fatalf("updates %+v", all)
	}
}

func TestDerivWatchFollowsEachMarket(t *testing.T) {
	f := &fakeDeriv{t: t, answer: func(req map[string]any) []any {
		code, _ := req["ticks"].(string)
		if code == "" {
			return nil
		}
		return []any{map[string]any{"msg_type": "tick", "tick": map[string]any{"symbol": code, "quote": 1234.5, "epoch": 1_700_000_000}}}
	}}
	d, stop := f.start()
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := make(chan Ticker, 4)
	go d.Watch(ctx, []string{"Deriv:R_75", "Deriv:BOOM1000"}, func(tk Ticker) { got <- tk })
	seen := map[string]float64{}
	for len(seen) < 2 {
		select {
		case tk := <-got:
			seen[tk.Symbol] = tk.Last
		case <-time.After(5 * time.Second):
			t.Fatalf("only %v", seen)
		}
	}
	if seen["Deriv:R_75"] != 1234.5 || seen["Deriv:BOOM1000"] != 1234.5 {
		t.Fatalf("tickers %v", seen)
	}
}

func TestDerivRefusalEndsTheStream(t *testing.T) {
	f := &fakeDeriv{t: t, answer: func(req map[string]any) []any {
		return []any{map[string]any{"msg_type": "ticks_history", "error": map[string]any{"code": "InvalidSymbol", "message": "Symbol R_999 invalid."}}}
	}}
	d, stop := f.start()
	defer stop()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := d.Stream(ctx, "Deriv:R_999", "1m", func(Bar, bool, int64) {})
	var de *DerivError
	if !errors.As(err, &de) || de.Code != "InvalidSymbol" {
		t.Fatalf("want InvalidSymbol, got %v", err)
	}
	if _, err := d.Klines(ctx, "Deriv:R_999", "1m", 0, 5); !errors.As(err, &de) {
		t.Fatalf("klines: %v", err)
	}
}

func TestParseDerivListReadsBothAPIs(t *testing.T) {
	current := `{"msg_type":"active_symbols","active_symbols":[
		{"underlying_symbol":"R_75","underlying_symbol_name":"Volatility 75 Index","market":"synthetic_index","pip_size":0.0001},
		{"underlying_symbol":"frxEURUSD","underlying_symbol_name":"EUR/USD","market":"forex","pip_size":0.00001}]}`
	legacy := `{"msg_type":"active_symbols","active_symbols":[
		{"symbol":"BOOM1000","display_name":"Boom 1000 Index","market":"synthetic_index","pip":0.001},
		{"symbol":"bad code!","display_name":"x","market":"forex","pip":0.1}]}`
	list, kinds, err := ParseDerivList([]byte(current))
	if err != nil || len(list) != 2 {
		t.Fatalf("%+v %v", list, err)
	}
	if list[0].ID != "Deriv:R_75" || list[0].Name != "Volatility 75 Index" || list[0].Tick != 0.0001 || kinds["Deriv:R_75"] != "synthetic_index" {
		t.Fatalf("current %+v %v", list[0], kinds)
	}
	list, _, err = ParseDerivList([]byte(legacy))
	if err != nil || len(list) != 1 || list[0].ID != "Deriv:BOOM1000" || list[0].Name != "Boom 1000 Index" || list[0].Tick != 0.001 {
		t.Fatalf("legacy %+v %v", list, err)
	}
	if _, _, err := ParseDerivList([]byte(`{"error":{"code":"RateLimit","message":"slow down"}}`)); err == nil {
		t.Fatal("an error answer read as a list")
	}
}

func TestDerivSymbolsAndCodes(t *testing.T) {
	f := &fakeDeriv{t: t, answer: func(req map[string]any) []any {
		return []any{map[string]any{"msg_type": "active_symbols", "active_symbols": []any{
			map[string]any{"underlying_symbol": "R_75", "underlying_symbol_name": "Volatility 75 Index", "market": "synthetic_index", "pip_size": 0.0001},
		}}}
	}}
	d, stop := f.start()
	defer stop()
	s, err := d.Symbols(context.Background(), "Deriv:R_75")
	if err != nil || len(s) != 1 || s[0].Base != "R_75" || s[0].Desc != "Volatility 75 Index" || s[0].Tick != 0.0001 {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := d.Symbols(context.Background(), "Deriv:NOPE"); err == nil {
		t.Fatal("unknown market found")
	}
	for _, bad := range []string{"R_75", "Deriv:", "Deriv:R 75", `Deriv:R"75`} {
		if _, err := derivCode(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if !IsDeriv("Deriv:R_75") || IsDeriv("Biquote:XAUUSD") {
		t.Fatal("IsDeriv")
	}
}

func TestDerivTickSteps(t *testing.T) {
	for _, c := range []struct {
		s    derivSymbol
		want float64
	}{
		{derivSymbol{Pip: 0.01}, 0.01},
		{derivSymbol{PipSize: 0.0001}, 0.0001},
		{derivSymbol{PipSize: 3}, 0.001}, // decimals, as ticks_history has it
		{derivSymbol{}, 0},
	} {
		if got := c.s.tick(); got < c.want*0.999 || got > c.want*1.001 {
			t.Errorf("%+v: %v, want %v", c.s, got, c.want)
		}
	}
}
