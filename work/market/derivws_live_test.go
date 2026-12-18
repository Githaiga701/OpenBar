package market

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestDerivLive asks Deriv itself: CANDLE_LIVE=1 go test -run DerivLive -v ./market
func TestDerivLive(t *testing.T) {
	if os.Getenv("CANDLE_LIVE") == "" {
		t.Skip("set CANDLE_LIVE=1 to ask Deriv")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	d := Deriv{}
	data, err := DerivList(ctx, nil)
	if err != nil {
		t.Fatal("list:", err)
	}
	list, kinds, err := ParseDerivList(data)
	if err != nil || len(list) < 20 {
		t.Fatalf("list: %d markets, %v", len(list), err)
	}
	t.Logf("%d markets; Deriv:R_75 is %q", len(list), kinds["Deriv:R_75"])
	bars, err := d.Klines(ctx, "Deriv:R_75", "5m", 0, 300)
	if err != nil || len(bars) < 250 {
		t.Fatalf("klines: %d bars, %v", len(bars), err)
	}
	if age := time.Since(time.UnixMilli(bars[len(bars)-1].T)); age > 15*time.Minute {
		t.Fatalf("newest 5m bar is %v old", age)
	}
	weeks, err := d.Klines(ctx, "Deriv:R_75", "1w", 0, 10)
	if err != nil || len(weeks) != 10 {
		t.Fatalf("weeks: %d, %v", len(weeks), err)
	}
	sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
	defer scancel()
	updates := 0
	d.Stream(sctx, "Deriv:R_75", "1m", func(b Bar, _ bool, _ int64) {
		if updates++; updates == 3 {
			t.Logf("streamed %+v", b)
			scancel()
		}
	})
	if updates < 3 {
		t.Fatalf("stream: %d updates in 20s", updates)
	}
	wctx, wcancel := context.WithTimeout(ctx, 20*time.Second)
	defer wcancel()
	seen := map[string]bool{}
	d.Watch(wctx, []string{"Deriv:R_75", "Deriv:BOOM1000"}, func(tk Ticker) {
		if seen[tk.Symbol] = true; len(seen) == 2 {
			wcancel()
		}
	})
	if len(seen) < 2 {
		t.Fatalf("watch: %v", seen)
	}
}
