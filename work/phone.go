package main

import (
	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	mobile "github.com/egoist/mygo/ui/mobile"

	"candle/lang"
)

// phoneLayout is whether the window is a phone: narrow, or short and not
// much wider than a phone held on its side. Below it the desktop's docked
// panels give way to drawers and sheets over the charts.
func phoneLayout(w, h float32) bool { return w < 680 || (h < 450 && w < 900) }

// setPhonePanel opens a phone's panel of kind — "watch", "book", "gex" or
// "draw" — over the charts, or closes it when kind is "" or the one already
// open. It never touches the desktop's a.set.OrderBook or a.set.GEX, so what
// is docked on a desktop is untouched by a phone.
func (a *application) setPhonePanel(kind string) {
	if a.phonePanel == kind {
		kind = ""
	}
	a.phonePanel = kind
	a.syncOrderBook()
	a.syncGEX()
	a.syncBooks()
	a.publishUI()
}

// orderBookActive is whether the order book's feed runs: docked on a desktop,
// or open in a phone's sheet.
func (a *application) orderBookActive() bool {
	return a.set.OrderBook || (a.compact && a.phonePanel == "book")
}

// gexActive is whether the GEX feed runs: docked on a desktop, or open in a
// phone's sheet.
func (a *application) gexActive() bool { return a.set.GEX || (a.compact && a.phonePanel == "gex") }

// sidePanelStyle sizes a side panel: docked at w DIPs wide on a desktop, or
// filling what a phone's drawer or sheet gives it at 0.
func sidePanelStyle(w float32) []mygostyle.Attr {
	if w <= 0 {
		return []mygostyle.Attr{mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0)}
	}
	return []mygostyle.Attr{mygostyle.Width(w), mygostyle.Height(mygostyle.Fill), mygostyle.NoShrink(true)}
}

// phoneDrawerWidth is how wide the watchlist's drawer is on a phone: most of
// a narrow window, but never so wide it leaves no scrim to tap to close it.
func (a *application) phoneDrawerWidth() float32 { return min(max(a.winW-48, 200), 340) }

// phoneWatchButton is the watchlist's button on a phone's top bar: it opens
// the watchlist's drawer, with no menu of where the list goes.
func (a *application) phoneWatchButton(t *ui.Theme, k palette) {
	b := ui.ButtonBase().Key("watch-compact").Style(mygostyle.Width(28), mygostyle.Height(28), mygostyle.NoShrink(true), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Radius(6), mygostyle.Cursor(mygostyle.CursorPointer)).Label(lang.T("自选列表"))
	b.Style(mygostyle.Hover(mygostyle.Background(k.hover)))
	b.Children(func() {
		ui.Icon(watchIcons[""]).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(t.TextMuted))
	})
	b.OnClick(func() {
		a.setPhonePanel("watch")
	})
}

// phoneBottomBar is the bar of four tabs across a phone's bottom: the
// watchlist, the order book, GEX and the drawing tools, each opening its
// panel over the charts.
func (a *application) phoneBottomBar(t *ui.Theme, k palette) {
	type phoneTab struct {
		kind, label string
		icon        *ui.SVG
	}
	tabs := []phoneTab{
		{"watch", lang.T("自选"), watchIcons[""]},
		{"book", lang.T("盘口"), orderBookIcon},
		{"gex", lang.T("GEX"), gexIcon},
		{"draw", lang.T("画线"), cursorIcon},
	}
	ui.Row().Key("phone-bar").Style(mygostyle.Width(mygostyle.Fill), mygostyle.Height(48), mygostyle.NoShrink(true), mygostyle.Background(k.bg), mygostyle.BorderColor(k.line), mygostyle.BorderWidth(1, 0, 0, 0)).Children(func() {
		for _, tab := range tabs {
			on := a.phonePanel == tab.kind
			ink := t.TextMuted
			if on {
				ink = k.accent
			}
			b := ui.ButtonBase().Key("phone-"+tab.kind).Style(mygostyle.Grow(1), mygostyle.Height(mygostyle.Fill), mygostyle.Align(mygostyle.Center), mygostyle.Justify(mygostyle.Center), mygostyle.Gap(6), mygostyle.Cursor(mygostyle.CursorPointer)).Label(tab.label)
			if on {
				b.Style(mygostyle.Background(k.chosen))
			}
			b.Children(func() {
				ui.Icon(tab.icon).Style(mygostyle.Width(18), mygostyle.Height(18), mygostyle.TextColor(ink))
				ui.Text(tab.label).Style(mygostyle.FontSize(12), mygostyle.TextColor(ink), mygostyle.SingleLine(true))
			})
			b.OnClick(func() {
				a.setPhonePanel(tab.kind)
			})
		}
	})
}

// phoneOverlays mounts a phone's panels over the charts: the watchlist's
// drawer at the end, the order book's and GEX's sheets from the bottom, and
// the drawing tools' drawer at the start. Each is open while a.phonePanel says
// so; closing one from its own side — its scrim, a drag or back — clears
// a.phonePanel and stops the feeds it had started.
func (a *application) phoneOverlays(region func(func(*ui.Theme, palette))) {
	if a.phoneOpen == nil {
		a.phoneOpen = make(map[string]*ui.Signal[bool], 4)
	}
	for _, kind := range []string{"watch", "book", "gex", "draw"} {
		if a.phoneOpen[kind] == nil {
			a.phoneOpen[kind] = ui.NewSignal(false)
		}
	}
	panelNow := modelValue(a, func() string { return a.phonePanel })
	// A panel opens and closes with a.phonePanel.
	ui.Watch(panelNow.Get, func(panel, _ string) {
		for kind, s := range a.phoneOpen {
			if want := panel == kind; s.Peek() != want {
				s.Set(want)
			}
		}
	})
	// Closing a panel from its own side clears a.phonePanel, so the bottom bar
	// stops showing it open and the feeds it started stop.
	for kind, s := range a.phoneOpen {
		kind := kind
		ui.Watch(s.Get, func(v, _ bool) {
			if v || a.phonePanel != kind {
				return
			}
			a.phonePanel = ""
			a.syncOrderBook()
			a.syncGEX()
			a.syncBooks()
			a.publishUI()
		})
	}
	// The widgets are made in a Dynamic, whose run is tracked: a drawer reads
	// the window's direction as it is made, and a body's or a DynamicOn's read
	// of it would go untracked. The Dynamic is made in region's apply, so the
	// panels carry the theme; remade as the theme or direction changes, each
	// keeps open as a.phoneOpen says.
	region(func(t *ui.Theme, k palette) {
		ui.Dynamic(func() {
			mobile.Drawer(a.phoneOpen["watch"], mobile.DrawerOptions{End: true, Width: a.phoneDrawerWidth()}, func() {
				ui.Column().Style(mygostyle.Width(mygostyle.Fill), mygostyle.Grow(1), mygostyle.MinHeight(0)).Children(func() {
					a.watchBar(t, k)
					a.watchTable(t, k, func() float32 { return a.phoneDrawerWidth() }, false)
					a.watchDetail(t, k)
				})
			})
			mobile.Sheet(a.phoneOpen["book"], mobile.SheetOptions{Detents: []float32{0.75, 0.95}, Label: lang.T("盘口深度")}, func() {
				a.orderBookPanel(t, k)
			})
			mobile.Sheet(a.phoneOpen["gex"], mobile.SheetOptions{Detents: []float32{0.75, 0.95}, Label: lang.T("期权 Gamma（GEX）")}, func() {
				a.gexPanel(t, k)
			})
			mobile.Drawer(a.phoneOpen["draw"], mobile.DrawerOptions{Width: float32(toolsW)}, func() {
				a.toolsColumnWidth(t, k, 0, false)
			})
		})
	})
}
