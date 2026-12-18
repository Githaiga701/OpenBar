package main

import (
	"fmt"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"candle/lang"
)

// A styleTemplate is the chart's look kept by name, as TradingView's chart
// templates: colors, lines, legend, scales and the rest of 外观, K线, 图表 and
// 坐标. Applying one leaves the window as it is: its theme, zoom, tab width
// and where the watchlist sits and how big.
type styleTemplate struct {
	Name  string
	Style style
}

func styleTemplateName(t *styleTemplate) string { return t.Name }

// windowOwn is st with what belongs to the window, not the chart's look, as
// from has it.
func windowOwn(st, from style) style {
	st.Theme, st.Zoom, st.TabWidth = from.Theme, from.Zoom, from.TabWidth
	st.Watchlist, st.WatchH, st.WatchW = from.Watchlist, from.WatchH, from.WatchW
	st.WatchDetail, st.WatchDetailH, st.WatchFolded = from.WatchDetail, from.WatchDetailH, from.WatchFolded
	return st
}

// saveStyleTemplate keeps the style the settings show as name, in place of
// one named alike.
func (a *application) saveStyleTemplate(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	a.set.StyleTemplates = putNamed(a.set.StyleTemplates, styleTemplate{Name: name, Style: a.set.Chart}, styleTemplateName)
	a.save()
}

// applyStyleTemplate puts tp's look on the chart; 确认 keeps it, 取消 puts
// back the one before, as for any other setting.
func (a *application) applyStyleTemplate(tp styleTemplate) {
	st := tp.Style
	st.fix()
	a.set.Chart = windowOwn(st, a.set.Chart)
	a.settingsRevision++
	a.publishUI()
	for _, cl := range a.allCells() {
		cl.repaintData()
	}
}

// deleteStyleTemplate forgets the template named name.
func (a *application) deleteStyleTemplate(name string) {
	a.set.StyleTemplates = slices.DeleteFunc(slices.Clone(a.set.StyleTemplates), func(o styleTemplate) bool { return o.Name == name })
	a.save()
	a.settingsRevision++
	a.publishUI()
}

// defaultStyleName is the first of 样式 1, 样式 2… not taken.
func (a *application) defaultStyleName() string {
	for i := 1; ; i++ {
		name := lang.F("样式 %d", i)
		if !slices.ContainsFunc(a.set.StyleTemplates, func(o styleTemplate) bool { return o.Name == name }) {
			return name
		}
	}
}

// styleTemplatesPage is the settings' 样式模板: the looks kept, a click on
// 套用 putting one on, and 存为样式模板 naming the one the settings show.
func (a *application) styleTemplatesPage(t *ui.Theme, k palette) {
	section(t, "样式模板")
	sectionNote(t, "把外观、K线、图表和坐标几页的设置存成模板，以后一点就换回来。主题、缩放和自选列表的位置不变。")
	if a.styleNaming {
		taken := func(name string) bool {
			return slices.ContainsFunc(a.set.StyleTemplates, func(o styleTemplate) bool { return o.Name == strings.TrimSpace(name) })
		}
		nameRow(k, "style-tpl-name", &a.styleName, &a.styleFocus, "模板名称", taken, func(keep bool) {
			if keep {
				a.saveStyleTemplate(a.styleName)
			}
			a.styleNaming = false
			a.settingsRevision++
			a.publishUI()
		})
	} else {
		ui.Row().Style(s.Width(s.Fill), s.Padding(0, 0, 8, 0)).Children(func() {
			ui.Button(lang.T("存为样式模板")).Key("style-tpl-save").OnClick(func() {
				a.styleNaming, a.styleName, a.styleFocus = true, a.defaultStyleName(), true
				a.settingsRevision++
				a.publishUI()
			})
		})
	}
	if len(a.set.StyleTemplates) == 0 && !a.styleNaming {
		ui.Text(lang.T("还没有样式模板。")).Style(s.FontSize(12), s.TextColor(t.TextMuted), s.Padding(4, 0))
	}
	for i, tp := range a.set.StyleTemplates {
		ui.Row().Key(fmt.Sprintf("style-tpl-%d", i)).Style(s.Width(s.Fill), s.Height(40), s.Gap(10), s.Align(s.Center), s.Padding(0, 8), s.Radius(6), s.BorderWidth(1), s.BorderColor(k.line)).Children(func() {
			ui.Box().Style(s.Width(28), s.Height(20), s.NoShrink(true), s.Radius(4), s.BorderWidth(1), s.BorderColor(k.line), s.Background(tp.Style.Background.or(k.bg)))
			ui.Box().Style(s.Width(8), s.Height(20), s.NoShrink(true), s.Radius(2), s.Background(tp.Style.Up.or(k.up)))
			ui.Box().Style(s.Width(8), s.Height(20), s.NoShrink(true), s.Radius(2), s.Background(tp.Style.Down.or(k.down)))
			ui.Text(tp.Name).Style(s.FontSize(13), s.FontWeight(600), s.Grow(1), s.MinWidth(0), s.SingleLine(true))
			ui.Button(lang.T("套用")).Key(fmt.Sprintf("style-tpl-apply-%d", i)).Label(lang.F("套用样式 %s", tp.Name)).OnClick(func() {
				a.applyStyleTemplate(tp)
			})
			legendButton(t, k, fmt.Sprintf("style-tpl-del-%d", i), lang.F("删除样式 %s", tp.Name), trashIcon).OnClick(func() {
				a.deleteStyleTemplate(tp.Name)
			})
		})
	}
}
