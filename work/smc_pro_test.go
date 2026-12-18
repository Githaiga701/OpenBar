package main

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"

	"candle/market"
	"candle/pine"
)

// SMC Pro marks structure, liquidity and inducement, scores its order
// blocks and keeps its stats table on a random walk of 15-minute bars.
func TestSMCProMarksTheChart(t *testing.T) {
	src, err := shipped.ReadFile("indicators/smc_pro.pine")
	if err != nil {
		t.Fatal(err)
	}
	s, err := pine.Compile(string(src))
	if err != nil {
		t.Fatal(err)
	}
	r := rand.New(rand.NewPCG(3, 7))
	const iv int64 = 900_000
	bars := make([]market.Bar, 3000)
	p := 2000.0
	for i := range bars {
		o := p
		c := o * (1 + r.NormFloat64()*0.002)
		bars[i] = market.Bar{T: int64(i) * iv, O: o, C: c, H: math.Max(o, c) * (1 + r.Float64()*0.0015), L: math.Min(o, c) * (1 - r.Float64()*0.0015), V: 1}
		p = c
	}
	m := s.Run(nil, bars, nil, 0, pine.Env{Tick: 0.01, Ticker: "XAUUSD", IntervalMs: iv, Period: "15", Loc: time.UTC, LastClosed: true})
	if m.Err != nil {
		t.Fatal(m.Err)
	}
	seen := map[string]bool{}
	for _, l := range m.Labels() {
		seen[l.Text] = true
	}
	for _, want := range []string{"BOS", "CHoCH", "MSS", "Sweep", "IDM", "Fakeout"} {
		if !seen[want] {
			t.Errorf("no %s on the chart: %v", want, seen)
		}
	}
	blocks := 0
	for _, b := range m.Boxes() {
		if len(b.Text) >= 3 && (b.Text[:3] == "POI" || b.Text[:2] == "OB" || b.Text == "BB") {
			blocks++
		}
	}
	if blocks == 0 {
		t.Error("no order blocks")
	}
	if tbs := m.Tables(); len(tbs) != 1 || tbs[0].Cells[0].Text != "Zone" {
		t.Errorf("stats table %+v", tbs)
	}
}
