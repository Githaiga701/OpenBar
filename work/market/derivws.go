package market

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// Deriv reads Deriv's public WebSocket API, no account or key needed: its
// synthetic indices (Volatility 75, Boom 1000, Crash 500, Step, Jump…),
// which trade round the clock and are quoted nowhere else, and its forex,
// commodities and crypto. Named "Deriv:R_75", Deriv's own code after the
// prefix.
//
// Deriv's bars carry no volume.
type Deriv struct {
	HTTP *http.Client
	// URL is the socket, "" to try derivEndpoints in order; for the tests.
	URL string
}

const (
	derivPrefix = "Deriv:"
	// derivPage is how many bars one request asks for: Deriv caps a request
	// at 5000, and a thousand is what the rest of OpenBar pages by.
	derivPage = 1000
	derivMax  = 5000
	// derivPing keeps a quiet socket open: Deriv drops one idle for two
	// minutes, and a forex pair is quiet all weekend.
	derivPing   = 30 * time.Second
	derivSilent = 90 * time.Second // nothing heard, pongs included: dead
	derivDial   = 15 * time.Second
	// derivRetry is the longest wait before a dropped stream is reopened.
	derivRetry = 30 * time.Second
)

// derivEndpoints are tried in order: the public endpoint of Deriv's current
// API, then the legacy one with Deriv's public test app_id.
var derivEndpoints = []string{
	"wss://api.derivws.com/trading/v1/options/ws/public",
	"wss://ws.derivws.com/websockets/v3?app_id=1089",
}

// derivLengths are the bars Deriv has; the others are made of these.
var derivLengths = []string{"1m", "2m", "3m", "5m", "10m", "15m", "30m", "1h", "2h", "4h", "8h", "1d"}

// IsDeriv is whether OpenBar's name for a market is one of Deriv's.
func IsDeriv(id string) bool { return strings.HasPrefix(id, derivPrefix) }

// DerivName is OpenBar's name for Deriv's code: "Deriv:R_75" for "R_75".
func DerivName(code string) string { return derivPrefix + code }

// derivCode is the market's code at Deriv: "R_75" for "Deriv:R_75".
func derivCode(id string) (string, error) {
	code, ok := strings.CutPrefix(id, derivPrefix)
	if !ok || code == "" || len(code) > 30 || strings.ContainsFunc(code, func(r rune) bool {
		return !(r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) {
		return "", fmt.Errorf("deriv: no market %q", id)
	}
	return code, nil
}

// derivGrouping is how Deriv's bars make interval's: its own longest that
// divides it, days for weeks and months. ok is false for one of its own.
func derivGrouping(interval string) (grouping, bool, error) {
	iv, ok := ParseInterval(interval)
	if !ok {
		return grouping{}, false, fmt.Errorf("deriv: no bars of %q", interval)
	}
	switch iv.Unit {
	case 'w':
		return grouping{iv: iv, base: "1d", n: 7 * iv.N, loc: time.UTC}, true, nil
	case 'M':
		return grouping{iv: iv, base: "1d", n: 31 * iv.N, loc: time.UTC}, true, nil
	}
	g, grouped, err := groupingOf(interval, derivLengths, time.UTC)
	if err != nil {
		return grouping{}, false, fmt.Errorf("deriv: %w", err)
	}
	return g, grouped, nil
}

// Klines returns up to limit bars opening at or before end (the newest when
// 0), oldest first.
func (d Deriv) Klines(ctx context.Context, symbol, interval string, end int64, limit int) ([]Bar, error) {
	g, grouped, err := derivGrouping(interval)
	if err != nil {
		return nil, err
	}
	if grouped {
		return g.klines(ctx, d, symbol, end, limit, derivPage)
	}
	code, err := derivCode(symbol)
	if err != nil {
		return nil, err
	}
	if limit <= 0 {
		return nil, nil
	}
	req := map[string]any{
		"ticks_history": code, "style": "candles", "granularity": g.iv.Ms() / 1000,
		"start": 1, "end": "latest", "count": min(limit, derivMax), "adjust_start_time": 1,
	}
	if end > 0 {
		req["end"] = strconv.FormatInt(end/1000, 10)
	}
	m, _, err := d.call(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("deriv %s: %w", code, err)
	}
	bars := m.bars()
	if end > 0 {
		bars = slices.DeleteFunc(bars, func(b Bar) bool { return b.T > end })
	}
	return bars[max(len(bars)-limit, 0):], nil
}

// Stream follows the newest bar of interval: the open bar so far, then each
// update Deriv pushes, the first of a new bar closing the one before. A
// dropped socket is reopened until ctx ends; an error Deriv itself answers,
// as for a market it does not have, ends the stream.
func (d Deriv) Stream(ctx context.Context, symbol, interval string, fn func(bar Bar, closed bool, at int64)) error {
	g, grouped, err := derivGrouping(interval)
	if err != nil {
		return err
	}
	if grouped {
		return g.stream(ctx, d, symbol, fn)
	}
	code, err := derivCode(symbol)
	if err != nil {
		return err
	}
	var cur Bar
	req := map[string]any{"ticks_history": code, "style": "candles", "granularity": g.iv.Ms() / 1000, "end": "latest", "count": 1, "subscribe": 1}
	return d.follow(ctx, []map[string]any{req}, func(m derivMsg) {
		now := time.Now().UnixMilli()
		switch {
		case len(m.Candles) > 0:
			bars := m.bars()
			nb := bars[len(bars)-1]
			if cur.T != 0 && nb.T > cur.T {
				fn(cur, true, now) // reconnected after a bar closed
			}
			if nb.T >= cur.T {
				cur = nb
				fn(cur, false, now)
			}
		case m.OHLC != nil:
			nb, at := m.OHLC.bar()
			if nb.T < cur.T {
				return
			}
			if cur.T != 0 && nb.T > cur.T {
				fn(cur, true, at)
			}
			cur = nb
			fn(cur, false, at)
		}
	})
}

// Watch follows the markets' prices, a tick at a time.
func (d Deriv) Watch(ctx context.Context, symbols []string, fn func(Ticker)) error {
	var reqs []map[string]any
	for _, s := range symbols {
		code, err := derivCode(s)
		if err != nil {
			return err
		}
		reqs = append(reqs, map[string]any{"ticks": code, "subscribe": 1})
	}
	if len(reqs) == 0 {
		<-ctx.Done()
		return ctx.Err()
	}
	return d.follow(ctx, reqs, func(m derivMsg) {
		if m.Tick == nil {
			return
		}
		if code, p := m.Tick.code(), float64(m.Tick.Quote); code != "" && p > 0 {
			fn(Ticker{Symbol: derivPrefix + code, Last: p})
		}
	})
}

// Symbols looks markets up by name: their name, and the step of their
// prices. One unknown name fails the lookup.
func (d Deriv) Symbols(ctx context.Context, names ...string) ([]Symbol, error) {
	m, _, err := d.call(ctx, map[string]any{"active_symbols": "brief"})
	if err != nil {
		return nil, fmt.Errorf("deriv symbols: %w", err)
	}
	by := make(map[string]derivSymbol, len(m.ActiveSymbols))
	for _, s := range m.ActiveSymbols {
		by[s.code()] = s
	}
	var out []Symbol
	for _, n := range names {
		code, err := derivCode(n)
		if err != nil {
			return nil, err
		}
		s, ok := by[code]
		if !ok {
			return nil, fmt.Errorf("deriv: no market %q", code)
		}
		out = append(out, Symbol{Name: derivPrefix + code, Base: code, Tick: s.tick(), Desc: s.name()})
	}
	return out, nil
}

// DerivList asks for every market Deriv offers, as its active_symbols answer.
func DerivList(ctx context.Context, c *http.Client) ([]byte, error) {
	_, raw, err := Deriv{HTTP: c}.call(ctx, map[string]any{"active_symbols": "brief"})
	return raw, err
}

// ParseDerivList reads Deriv's markets as OpenBar's: "Deriv:R_75",
// "Volatility 75 Index". The kinds are Deriv's own markets, by OpenBar's
// name: synthetic_index, forex, indices, commodities, cryptocurrency.
func ParseDerivList(data []byte) ([]Instrument, map[string]string, error) {
	var m derivMsg
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, nil, err
	}
	if m.Error != nil {
		return nil, nil, m.Error
	}
	if m.ActiveSymbols == nil {
		return nil, nil, errors.New("deriv: no markets in the answer")
	}
	out := make([]Instrument, 0, len(m.ActiveSymbols))
	kinds := make(map[string]string, len(m.ActiveSymbols))
	for _, s := range m.ActiveSymbols {
		code := s.code()
		if _, err := derivCode(derivPrefix + code); err != nil {
			continue
		}
		id := derivPrefix + code
		out = append(out, Instrument{ID: id, Code: code, Name: s.name(), Tick: s.tick()})
		if s.Market != "" {
			kinds[id] = s.Market
		}
	}
	slices.SortFunc(out, func(a, b Instrument) int { return strings.Compare(a.ID, b.ID) })
	return out, kinds, nil
}

// dial opens a socket to Deriv: d.URL, or the first of derivEndpoints that
// answers.
func (d Deriv) dial(ctx context.Context) (*websocket.Conn, error) {
	urls := derivEndpoints
	if d.URL != "" {
		urls = []string{d.URL}
	}
	var errs []error
	for _, u := range urls {
		dctx, cancel := context.WithTimeout(ctx, derivDial)
		conn, _, err := websocket.Dial(dctx, u, &websocket.DialOptions{HTTPClient: d.HTTP})
		cancel()
		if err == nil {
			conn.SetReadLimit(8 << 20) // active_symbols is a few hundred KB
			return conn, nil
		}
		errs = append(errs, err)
		if ctx.Err() != nil {
			break
		}
	}
	return nil, fmt.Errorf("deriv: %w", errors.Join(errs...))
}

func derivSend(ctx context.Context, conn *websocket.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(ctx, derivDial)
	defer cancel()
	return conn.Write(wctx, websocket.MessageText, data)
}

func derivRead(ctx context.Context, conn *websocket.Conn) (derivMsg, []byte, error) {
	rctx, cancel := context.WithTimeout(ctx, derivSilent)
	defer cancel()
	_, data, err := conn.Read(rctx)
	if err != nil {
		return derivMsg{}, nil, err
	}
	var m derivMsg
	if err := json.Unmarshal(data, &m); err != nil {
		return derivMsg{}, nil, fmt.Errorf("deriv: %w", err)
	}
	return m, data, nil
}

// call sends one request on a socket of its own and returns the answer.
func (d Deriv) call(ctx context.Context, req map[string]any) (derivMsg, []byte, error) {
	conn, err := d.dial(ctx)
	if err != nil {
		return derivMsg{}, nil, err
	}
	defer conn.CloseNow()
	req = cloneReq(req)
	req["req_id"] = 1
	if err := derivSend(ctx, conn, req); err != nil {
		return derivMsg{}, nil, fmt.Errorf("deriv: %w", err)
	}
	for {
		m, raw, err := derivRead(ctx, conn)
		if err != nil {
			return derivMsg{}, nil, err
		}
		if m.MsgType == "ping" {
			continue
		}
		if m.Error != nil {
			return derivMsg{}, nil, m.Error
		}
		return m, raw, nil
	}
}

func cloneReq(req map[string]any) map[string]any {
	out := make(map[string]any, len(req)+1)
	for k, v := range req {
		out[k] = v
	}
	return out
}

// follow sends reqs, each a subscription, and hands on what Deriv pushes,
// reopening a dropped socket, waiting longer each time it drops at once,
// until ctx ends. An error Deriv answers ends it: asking again would only be
// refused again.
func (d Deriv) follow(ctx context.Context, reqs []map[string]any, on func(derivMsg)) error {
	wait := time.Second
	for {
		start := time.Now()
		err := d.session(ctx, reqs, on)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var de *DerivError
		if errors.As(err, &de) {
			return err
		}
		if time.Since(start) > time.Minute {
			wait = time.Second
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
		wait = min(wait*2, derivRetry)
	}
}

// session is one socket of follow's: its subscriptions, pinged while quiet.
func (d Deriv) session(ctx context.Context, reqs []map[string]any, on func(derivMsg)) error {
	conn, err := d.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.CloseNow()
	sctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i, r := range reqs {
		r = cloneReq(r)
		r["req_id"] = i + 1
		if err := derivSend(sctx, conn, r); err != nil {
			return err
		}
	}
	go func() {
		t := time.NewTicker(derivPing)
		defer t.Stop()
		for {
			select {
			case <-sctx.Done():
				return
			case <-t.C:
				if derivSend(sctx, conn, map[string]any{"ping": 1}) != nil {
					conn.CloseNow()
					return
				}
			}
		}
	}()
	for {
		m, _, err := derivRead(sctx, conn)
		if err != nil {
			return err
		}
		if m.Error != nil {
			// One market of several refused (a pair closed for the
			// weekend) leaves the others; a lone one ends the stream.
			if len(reqs) == 1 {
				return m.Error
			}
			continue
		}
		on(m)
	}
}

// DerivError is an error Deriv answered with: "InvalidSymbol" and its words.
type DerivError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *DerivError) Error() string { return "deriv: " + e.Code + ": " + e.Message }

// derivMsg is any of Deriv's answers, the fields OpenBar reads.
type derivMsg struct {
	MsgType       string        `json:"msg_type"`
	Error         *DerivError   `json:"error"`
	Candles       []derivCandle `json:"candles"`
	OHLC          *derivOHLC    `json:"ohlc"`
	Tick          *derivTick    `json:"tick"`
	ActiveSymbols []derivSymbol `json:"active_symbols"`
}

// bars are the candles of the answer, oldest first.
func (m derivMsg) bars() []Bar {
	out := make([]Bar, 0, len(m.Candles))
	for _, c := range m.Candles {
		if c.Epoch <= 0 {
			continue
		}
		out = append(out, Bar{T: int64(c.Epoch) * 1000, O: float64(c.Open), H: float64(c.High), L: float64(c.Low), C: float64(c.Close)})
	}
	slices.SortFunc(out, func(a, b Bar) int { return cmp.Compare(a.T, b.T) })
	return out
}

type derivCandle struct {
	Epoch                  derivInt `json:"epoch"`
	Open, High, Low, Close derivNum
}

// derivOHLC is a pushed update of the open bar.
type derivOHLC struct {
	OpenTime               derivInt `json:"open_time"`
	Epoch                  derivInt `json:"epoch"`
	Open, High, Low, Close derivNum
}

// bar is the update as a bar, and when it was made in Unix ms.
func (o derivOHLC) bar() (Bar, int64) {
	at := int64(o.Epoch) * 1000
	if at == 0 {
		at = time.Now().UnixMilli()
	}
	return Bar{T: int64(o.OpenTime) * 1000, O: float64(o.Open), H: float64(o.High), L: float64(o.Low), C: float64(o.Close)}, at
}

type derivTick struct {
	Symbol     string   `json:"symbol"`
	Underlying string   `json:"underlying_symbol"`
	Quote      derivNum `json:"quote"`
	Epoch      derivInt `json:"epoch"`
}

func (t derivTick) code() string { return cmp.Or(t.Underlying, t.Symbol) }

// derivSymbol is one market of active_symbols: the current API's fields
// and the legacy one's.
type derivSymbol struct {
	Symbol               string   `json:"symbol"`
	UnderlyingSymbol     string   `json:"underlying_symbol"`
	DisplayName          string   `json:"display_name"`
	UnderlyingSymbolName string   `json:"underlying_symbol_name"`
	Market               string   `json:"market"`
	Pip                  derivNum `json:"pip"`
	PipSize              derivNum `json:"pip_size"`
}

func (s derivSymbol) code() string { return cmp.Or(s.UnderlyingSymbol, s.Symbol) }
func (s derivSymbol) name() string { return cmp.Or(s.UnderlyingSymbolName, s.DisplayName) }

// tick is the step of the market's prices: pip_size where it is a step,
// as the legacy pip is; where it is the decimals, as for the ticks it
// annotates, a step of that many.
func (s derivSymbol) tick() float64 {
	for _, v := range []float64{float64(s.Pip), float64(s.PipSize)} {
		switch {
		case v > 0 && v < 1:
			return v
		case v >= 1 && v <= 10 && v == float64(int(v)):
			return 1 / pow10(int(v))
		}
	}
	return 0
}

func pow10(n int) float64 {
	p := 1.0
	for range n {
		p *= 10
	}
	return p
}

// derivNum is a price as Deriv sends it: a number, or a number in a string
// as its ohlc updates have it.
type derivNum float64

func (n *derivNum) UnmarshalJSON(b []byte) error {
	b = bytes.Trim(b, `"`)
	if len(b) == 0 || string(b) == "null" {
		*n = 0
		return nil
	}
	f, err := strconv.ParseFloat(string(b), 64)
	if err != nil {
		return err
	}
	*n = derivNum(f)
	return nil
}

// derivInt is an epoch, a number or a number in a string.
type derivInt int64

func (n *derivInt) UnmarshalJSON(b []byte) error {
	var f derivNum
	if err := f.UnmarshalJSON(b); err != nil {
		return err
	}
	*n = derivInt(f)
	return nil
}
