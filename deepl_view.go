package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// deeplUsageChip is DeepL's usage in the results toolbar while DeepL
// translates: what the keys have left, kept current after each
// translation. Clicking it reads the usage from DeepL again.
func (a *app) deeplUsageChip(c *ui.Context, pal palette) {
	if !a.cfg.UseDeepL() || len(a.cfg.DeepLKeys) == 0 {
		return
	}
	views := deeplKeys.views(a.cfg.DeepLKeys)
	text, low := deeplSummary(views)
	if text == "" {
		return
	}
	lines := make([]string, 0, len(views)+1)
	for _, v := range views {
		lines = append(lines, v.Mask+"："+deeplKeyLine(v))
	}
	lines = append(lines, "点击刷新用量")
	col := pal.muted
	if low {
		col = pal.orange
	}
	el := ui.Row(c).Gap(5).Padding(4, 9).Radius(6).AlignItems(ui.Center).Shrink(0)
	if el.Hovered() {
		el.Background(pal.secondaryBtn)
	}
	el.Children(func() {
		if deeplKeys.isFetching() {
			spinnerRing(c, pal)
		}
		ui.Text(c, text).FontSize(12).TextColor(col).SingleLine()
	})
	el.Cursor(ui.CursorPointer).Label(text).Tooltip(strings.Join(lines, "\n"))
	if el.Clicked() {
		go a.refreshDeepLUsage(0)
	}
}

// deeplUsageText is what deeplUsageChip says, or "" when it shows nothing.
func (a *app) deeplUsageText() string {
	if !a.cfg.UseDeepL() || len(a.cfg.DeepLKeys) == 0 {
		return ""
	}
	text, _ := deeplSummary(deeplKeys.views(a.cfg.DeepLKeys))
	return text
}
