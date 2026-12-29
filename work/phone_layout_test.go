package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// phoneTester is testApp in a phone's window — 390×844, the insets a phone
// gives it — laid out and painted.
func phoneTester(t *testing.T) (*application, *ui.Tester) {
	t.Helper()
	a := testApp()
	tt := ui.NewTesterWith(a.render, 390, 844, ui.TesterOptions{Dark: true})
	tt.SetInsets(28, 0, 24, 0)
	tt.Frame()
	tt.Frame()
	return a, tt
}

// settle lets a drawer's or a sheet's open or close animation run and its
// content mount or go: closing keeps it mounted for the 400ms it takes to
// slide away.
func settle(tt *ui.Tester) {
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
	tt.Frame()
}

func wantFound(t *testing.T, tt *ui.Tester, s string) ui.Rect {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("%q is not on the window", s)
	}
	return r
}

func wantGone(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	if _, ok := tt.Find(s); ok {
		t.Fatalf("%q is still on the window", s)
	}
}

func wantHygiene(t *testing.T, tt *ui.Tester) {
	t.Helper()
	if u, w, e := tt.Untracked(), tt.OwnedWrites(), tt.StaticEffects(); len(u)+len(w)+len(e) > 0 {
		t.Fatalf("untracked %v; owned writes %v; static effects %v", u, w, e)
	}
}

// A phone's window drops the docked panels for a bar of tabs along the bottom
// and a top bar folded to its icons, all of it inside the window.
func TestPhoneLayout(t *testing.T) {
	a, tt := phoneTester(t)
	if !a.compact {
		t.Fatal("a 390×844 window is not laid out as a phone")
	}
	// The top bar keeps the market, the bar size, the chart's kind and the
	// buttons that open panels, and the settings; each is inside the window.
	for _, s := range []string{"切换品种", "切换周期", "指标", "警报", "工具", "选择布局", "图表设置"} {
		r := wantFound(t, tt, s)
		if r.X < 0 || r.X+r.W > 390 {
			t.Errorf("%q at %+v is past the window's width", s, r)
		}
	}
	// The left group does not reach the settings at the right.
	if left, right := wantFound(t, tt, "选择布局"), wantFound(t, tt, "图表设置"); left.X+left.W > right.X {
		t.Errorf("the top bar's left (%+v) overlaps its right (%+v)", left, right)
	}
	// The bottom bar's four tabs.
	for _, s := range []string{"自选", "盘口", "GEX", "画线"} {
		wantFound(t, tt, s)
	}
	// The desktop's docked panels are gone: with the order book and GEX off in
	// the settings, their panels were never mounted, and the watchlist and
	// tools columns fold into the phone's panels.
	if a.set.OrderBook || a.set.GEX {
		t.Fatal("the test app starts with the order book and GEX docked")
	}
	wantHygiene(t, tt)
}

// Each phone panel opens over the charts and closes again, leaving the
// desktop's settings alone and the feeds it started stopped.
func TestPhonePanels(t *testing.T) {
	a, tt := phoneTester(t)

	// The watchlist's drawer, opened by its tab.
	click(t, tt, "自选")
	settle(tt)
	if a.phonePanel != "watch" {
		t.Fatalf("the 自选 tab left the panel %q", a.phonePanel)
	}
	wantFound(t, tt, "打开品种搜索")
	a.setPhonePanel("")
	settle(tt)
	wantGone(t, tt, "打开品种搜索")

	// The order book's sheet leaves a.set.OrderBook alone and stops its feed.
	a.toggleOrderBook()
	settle(tt)
	if a.set.OrderBook {
		t.Error("a phone's order book sheet changed the desktop's setting")
	}
	if a.phonePanel != "book" {
		t.Fatalf("toggleOrderBook left the panel %q", a.phonePanel)
	}
	wantFound(t, tt, "关闭盘口深度")
	a.toggleOrderBook()
	settle(tt)
	wantGone(t, tt, "关闭盘口深度")
	if a.orderBookActive() {
		t.Error("closing the sheet left the order book's feed running")
	}

	// GEX's sheet, as the order book's.
	a.toggleGEX()
	settle(tt)
	if a.set.GEX || a.phonePanel != "gex" {
		t.Fatalf("toggleGEX: set.GEX %v, panel %q", a.set.GEX, a.phonePanel)
	}
	wantFound(t, tt, "关闭期权 Gamma")
	a.toggleGEX()
	settle(tt)
	wantGone(t, tt, "关闭期权 Gamma")

	// The drawing tools' drawer: the tools, without the column's fold button.
	a.setPhonePanel("draw")
	settle(tt)
	wantFound(t, tt, "光标")
	wantGone(t, tt, "画图工具栏：收起")
	a.setPhonePanel("")
	settle(tt)
	wantGone(t, tt, "光标")

	wantHygiene(t, tt)
}

// A phone's dialogs stay inside the window.
func TestPhoneDialogsFit(t *testing.T) {
	a, tt := phoneTester(t)
	fits := func(s string) {
		t.Helper()
		r := wantFound(t, tt, s)
		if r.X < 0 || r.Y < 0 || r.X+r.W > 390 || r.Y+r.H > 844 {
			t.Errorf("%q at %+v is past the window", s, r)
		}
	}
	a.openSettings()
	tt.Frame()
	tt.Frame()
	fits("关闭设置")
	click(t, tt, "关闭设置")

	a.openAlerts(0)
	tt.Frame()
	tt.Frame()
	fits("关闭警报")
	click(t, tt, "关闭警报")

	a.indList = true
	a.publishUI()
	tt.Frame()
	tt.Frame()
	fits("关闭指标列表")
	click(t, tt, "关闭指标列表")
	wantHygiene(t, tt)

	// The symbol search last: its results read the search's state as they are
	// built, a read that predates the phone layout and is none of its doing.
	a.openSymSearch("")
	tt.Frame()
	tt.Frame()
	fits("关闭搜索")
}

// Turning the phone and then widening it past the line lays it out as a
// desktop again, closing whatever a phone had open.
func TestPhoneResize(t *testing.T) {
	a, tt := phoneTester(t)
	a.setPhonePanel("book")
	settle(tt)
	if !a.compact || a.phonePanel != "book" {
		t.Fatalf("before the turn: compact %v, panel %q", a.compact, a.phonePanel)
	}

	// On its side the window is still a phone.
	tt.Resize(844, 390)
	tt.SetInsets(0, 44, 0, 44)
	settle(tt)
	if !a.compact {
		t.Error("844×390 is not laid out as a phone")
	}

	// Wide, it is a desktop again, and the phone's panel is closed.
	tt.Resize(1320, 820)
	settle(tt)
	if a.compact {
		t.Error("a 1320×820 window is still laid out as a phone")
	}
	if a.phonePanel != "" {
		t.Errorf("widening left the phone's panel %q open", a.phonePanel)
	}
	wantGone(t, tt, "关闭盘口深度")
	wantHygiene(t, tt)
}
