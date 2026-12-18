package main

import (
	"encoding/json"
	"testing"

	mygostyle "github.com/egoist/mygo/style"
)

// A look saved on the 样式模板 page comes back in one click, the window's
// own settings (theme, zoom, the watchlist's place) left as they are.
func TestStyleTemplatesSaveAndApply(t *testing.T) {
	a := testApp()
	tt := newTester(a, true)
	openSettings(t, tt, "样式模板")
	look := &a.set.Chart
	look.BgGradient, look.Background, look.Background2 = true, hexColor(mygostyle.Hex("#101820")), hexColor(mygostyle.Hex("#2a3b4c"))
	look.CrossWidth, look.GridStyle, look.LastStyle, look.LastWidth = 3, "dotted", "solid", 2
	look.AxisColor, look.Watchlist, look.Zoom = hexColor(mygostyle.Hex("#ff8800")), "bottom", 1.25
	click(t, tt, "存为样式模板")
	click(t, tt, "保存")
	if len(a.set.StyleTemplates) != 1 || a.set.StyleTemplates[0].Name != "样式 1" || !a.set.StyleTemplates[0].Style.BgGradient {
		t.Fatalf("saved %+v", a.set.StyleTemplates)
	}

	a.set.Chart = defaultStyle()
	a.set.Chart.Watchlist, a.set.Chart.Zoom = "hidden", 1
	a.applyStyleTemplate(a.set.StyleTemplates[0])
	got := a.set.Chart
	if !got.BgGradient || got.Background2 != look.Background2 || got.CrossWidth != 3 || got.GridStyle != "dotted" || got.LastWidth != 2 || got.AxisColor != look.AxisColor {
		t.Fatalf("applied %+v", got)
	}
	if got.Watchlist != "hidden" || got.Zoom != 1 {
		t.Fatalf("the window changed: watchlist %q zoom %v", got.Watchlist, got.Zoom)
	}
	tt.Frame() // the chart paints its gradient, dotted grid and wide lines
	tt.Frame()

	a.deleteStyleTemplate("样式 1")
	if len(a.set.StyleTemplates) != 0 {
		t.Fatalf("not deleted: %+v", a.set.StyleTemplates)
	}
}

// A damaged file's widths and line styles fall back to the defaults, its
// templates' too.
func TestStyleLineSettingsFix(t *testing.T) {
	st := defaultStyle()
	st.CrossWidth, st.LastWidth, st.GridStyle, st.LastStyle = 9, -1, "wavy", "zigzag"
	data, _ := json.Marshal(settings{Chart: st, StyleTemplates: []styleTemplate{{Name: "x", Style: st}, {Name: " ", Style: st}}})
	s := parseSettings(data)
	for _, got := range []style{s.Chart, s.StyleTemplates[0].Style} {
		if got.CrossWidth != 0 || got.LastWidth != 0 || got.GridStyle != "" || got.LastStyle != "" {
			t.Fatalf("not fixed: %+v", got)
		}
	}
	if len(s.StyleTemplates) != 1 {
		t.Fatalf("a nameless template kept: %+v", s.StyleTemplates)
	}
	if st.gridPattern() != "wavy" || (&style{}).gridPattern() != "solid" || st.lineW(0, 0.5) != 0.5 || st.lineW(3, 0.5) != 1.5 {
		t.Fatal("gridPattern or lineW")
	}
}

// The background takes a color, and a second one for a gradient.
func TestBackgroundWells(t *testing.T) {
	a := testApp()
	tt := newTester(a, true)
	openSettings(t, tt, "图表")
	if r := findBounds(t, tt, "背景"); r.W <= 0 {
		t.Fatalf("the background's well has no size: %+v", r)
	}
	if _, ok := tt.Find("背景底部颜色"); ok {
		t.Fatal("a solid background has a second well")
	}
	click(t, tt, "纯色")
	click(t, tt, "渐变")
	if !a.set.Chart.BgGradient {
		t.Fatal("渐变 not set")
	}
	if r := findBounds(t, tt, "背景底部颜色"); r.W <= 0 {
		t.Fatalf("the gradient's second well has no size: %+v", r)
	}
	click(t, tt, "背景")
	tt.Frame()
}
