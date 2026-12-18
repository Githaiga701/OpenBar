package main

import (
	"context"
	"testing"

	"candle/market"
)

const derivListJSON = `{"msg_type":"active_symbols","active_symbols":[
	{"underlying_symbol":"R_75","underlying_symbol_name":"Volatility 75 Index","market":"synthetic_index","pip_size":0.0001},
	{"underlying_symbol":"BOOM1000","underlying_symbol_name":"Boom 1000 Index","market":"synthetic_index","pip_size":0.001},
	{"underlying_symbol":"frxXAUUSD","underlying_symbol_name":"Gold/USD","market":"commodities","pip_size":0.01}]}`

// Deriv's markets load into the search, filed under its own sections, and
// chart from its feed.
func TestDerivMarkets(t *testing.T) {
	a := testApp()
	a.spawn = func(f func()) { f() }
	a.dvFetch = func(context.Context) ([]byte, error) { return []byte(derivListJSON), nil }
	a.loadDeriv()
	if len(a.dvList) != 3 || a.dvKinds["Deriv:R_75"] != "dv_synthetic" || a.dvKinds["Deriv:frxXAUUSD"] != "dv_commodity" {
		t.Fatalf("list %+v kinds %v", a.dvList, a.dvKinds)
	}
	if _, ok := a.feedOf("Deriv:R_75").(market.Deriv); !ok {
		t.Fatalf("Volatility 75 comes from %T", a.feedOf("Deriv:R_75"))
	}
	if got := sectionOf("Deriv:R_75"); got != "deriv" {
		t.Fatalf("the section is %q", got)
	}
	if tag := exchangeTag("Deriv:R_75"); tag != "Deriv" {
		t.Fatalf("the tag is %q", tag)
	}
	if v := venue("Deriv:R_75"); v != "Deriv" {
		t.Fatalf("the venue is %q", v)
	}
	if got := symbolExchange("Deriv:R_75"); got != "Deriv" {
		t.Fatalf("the exchange filter reads %q", got)
	}
	if tick := a.tick("Deriv:BOOM1000"); tick != 0.001 {
		t.Fatalf("the step is %v", tick)
	}
	if after := a.after("Deriv:R_75"); after != " Volatility 75 Index" {
		t.Fatalf("after the name: %q", after)
	}
	if hits := a.findings("volatility", 5); len(hits) == 0 || hits[0].Symbol != "Deriv:R_75" {
		t.Fatalf("volatility found %+v", hits)
	}
	if hits := a.findings("BOOM1000", 5); len(hits) == 0 || hits[0].Symbol != "Deriv:BOOM1000" {
		t.Fatalf("BOOM1000 found %+v", hits)
	}
	groups := byFeed([]string{"Deriv:R_75", "BTCUSDT", "Deriv:BOOM1000"})
	if len(groups) != 2 || len(groups[1]) != 2 {
		t.Fatalf("%v", groups)
	}
	if got := sectionLabel("dv_synthetic"); got != "Deriv 合成指数" {
		t.Fatalf("label %q", got)
	}
}

// A list that does not come leaves the search as it was, to be asked again.
func TestDerivListFailureKeepsTheSearch(t *testing.T) {
	a := testApp()
	a.spawn = func(f func()) { f() }
	a.dvFetch = func(context.Context) ([]byte, error) {
		return []byte(`{"error":{"code":"RateLimit","message":"slow"}}`), nil
	}
	a.loadDeriv()
	if a.dvList != nil || a.dvFailed.IsZero() || a.dvLoading {
		t.Fatalf("list %v failed %v loading %v", a.dvList, a.dvFailed, a.dvLoading)
	}
}
