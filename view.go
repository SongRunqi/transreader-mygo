package main

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

// headerHeight is the height of the header the view draws under the traffic
// lights, as the web UI's 38px app-header.
const headerHeight float32 = 38

// The widths at which the header changes what it shows, in DIPs: below
// labelledWidth the tabs keep their icons alone, and below centredWidth the
// spacer that centres them goes, as there is no room for it.
const (
	labelledWidth float32 = 630
	centredWidth  float32 = 452
)

// The widths of the tab bar, in DIPs, with its labels and with its icons
// alone: what the header needs free in its middle to centre it.
const (
	tabsLabelledWidth float32 = 330
	tabsIconWidth     float32 = 145
)

// headerLayout gives side, how much room each side of the header keeps
// when the tabs are centred on the window: the wider of the left inset, the
// traffic lights on macOS, and the right one, the pin and the window
// buttons on Windows. On macOS the left wins, as before; on Windows the right does,
// where the buttons alone are about 140 wide and nothing is on the left.
//
// withLabels says whether the tabs keep their labels, and centred whether
// they are centred on the window, for a window this wide.
func headerLayout(width, leftPad, edge, pinWidth float32) (side float32, withLabels, centred bool) {
	side = max(leftPad, edge+pinWidth+6)
	withLabels = width >= labelledWidth && width-2*side >= tabsLabelledWidth
	tabs := tabsIconWidth
	if withLabels {
		tabs = tabsLabelledWidth
	}
	centred = width >= centredWidth && width-2*side >= tabs
	return side, withLabels, centred
}

// view builds the whole window: the header with the tabs, and the content.
func (a *app) view(c *ui.Context) {
	pal := paletteFor(a.dark(c))
	bar := c.TitleBar()

	ui.Column(c).Fill().Background(pal.bg).Font(fontSans).Bind(&a.root).Children(func() {
		a.header(c, pal, bar)
		ui.Column(c).Grow(1).Children(func() {
			a.content(c, pal)
		})
	})
	// The install confirmation is an overlay, so it shows from any tab, and
	// from the menu's entry too.
	a.installDialog(c)
}

// header draws the title bar zone: the traffic lights sit in it, and the
// buttons line up with their centre.
func (a *app) header(c *ui.Context, pal palette, bar ui.TitleBar) {
	// leftPad keeps clear of the traffic lights, edge of Windows' buttons.
	leftPad, edge := headerInsets(bar)
	headerBg := pal.bg
	if a.dark(c) {
		headerBg = pal.bg.Mix(ui.Hex("#282828"), 0.72)
	} else {
		headerBg = pal.bg.Mix(ui.Hex("#F6F6F6"), 0.75)
	}

	// The pin sits at the right edge of the header, out of the flow. The tabs
	// are centred on the window when there is room: each side keeps clear of
	// what sits on it, the traffic lights on the left on macOS, the pin and
	// Windows' buttons on the right, by the wider of the two, so that the
	// row's middle is the window's. In a narrower window that goes, and the
	// tabs follow the lights.
	const pinWidth float32 = 28
	width, _ := c.Size()
	side, withLabels, centred := headerLayout(width, leftPad, edge, pinWidth)

	ui.Row(c).Height(headerHeight).Shrink(0).
		PaddingStart(leftPad).PaddingEnd(edge).
		AlignItems(ui.Center).
		Background(headerBg).
		BorderWidth(0, 0, 0.5, 0).BorderColor(pal.border).
		DragWindow().
		Children(func() {
			center := ui.Row(c).Grow(1).AlignItems(ui.Center).Clip()
			if centred {
				center.Justify(ui.Center).PaddingStart(side - leftPad).PaddingEnd(side - edge)
			} else {
				// Too narrow to centre them: they follow the buttons, clear
				// of the pin.
				center.Justify(ui.Start).PaddingStart(8).PaddingEnd(pinWidth + 6)
			}
			center.Children(func() {
				a.tabs(c, pal, withLabels)
			})
			pin := ui.Box(c).Size(pinWidth, 22).Absolute().Right(edge).Top(8)
			pin.Children(func() {
				if headerButton(c, pal, iconPin, "窗口置顶", a.pinned) {
					a.setPinned(!a.pinned)
				}
			})
		})
}

// tabs draws the tab bar in the middle of the header. A narrow window leaves
// no room for the labels beside the header's buttons, so they go, and the
// icons stand for the tabs on their own.
func (a *app) tabs(c *ui.Context, pal palette, withLabels bool) {
	items := []struct {
		label string
		icon  *ui.SVG
		tab   int
	}{
		{"翻译", iconTranslate, tabResults},
		{"词库", iconBook, tabVocab},
		{"阅读", iconJournal, tabReading},
		{"统计", iconChart, tabStats},
		{"设置", iconGear, tabSettings},
	}
	ui.Row(c).Gap(2).AlignItems(ui.Center).Padding(2).
		Radius(8).Background(pal.text.Alpha(0.04)).
		Children(func() {
			for _, it := range items {
				tabButton(c, pal, it.icon, it.label, a.tab == it.tab, withLabels, func() { a.selectTab(it.tab) })
			}
		})
}

// tabButton is one tab: its icon and, when there is room, its label.
func tabButton(c *ui.Context, pal palette, icon *ui.SVG, label string, active, withLabel bool, onClick func()) {
	bg := ui.Transparent
	color := pal.muted
	if active {
		bg = pal.bg
		color = pal.text
	}
	el := ui.Row(c).Gap(5).Padding(4, 10).Radius(6).AlignItems(ui.Center).Background(bg)
	if !withLabel {
		el.Padding(4, 7)
	}
	if active {
		el.Shadow(0, 1, 2, 0, ui.RGBA(44, 42, 37, 0.08))
	}
	if el.Hovered() && !active {
		el.Background(pal.text.Alpha(0.05))
		color = pal.text
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(color)
		if withLabel {
			ui.Text(c, label).FontSize(12).TextColor(color)
			if active {
				el.FontWeight(600)
			}
		}
	})
	el.Label(label).Cursor(ui.CursorPointer)
	if el.Clicked() {
		onClick()
	}
}

// headerButton draws a 28×22 header button, reporting a click this frame.
func headerButton(c *ui.Context, pal palette, icon *ui.SVG, tip string, active bool) bool {
	bg := ui.Transparent
	if active {
		bg = pal.primary.Alpha(0.14)
	}
	el := ui.Row(c).Size(28, 22).Center().Radius(4).Background(bg)
	if el.Hovered() && !active {
		el.Background(pal.text.Alpha(0.06))
	}
	color := pal.muted
	if active {
		color = pal.primary
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(13).TextColor(color)
	})
	el.Tooltip(tip).Label(tip).Cursor(ui.CursorPointer)
	return el.Clicked()
}

// content is the tab area on the left of the rail.
func (a *app) content(c *ui.Context, pal palette) {
	switch a.tab {
	case 0:
		a.resultsView(c, pal)
	case 1:
		a.vocabView(c, pal)
	case 2:
		a.readingView(c, pal)
	case tabStats:
		a.statsView(c, pal)
	case tabSettings:
		a.settingsView(c, pal)
	}
}

// resultsWidth is how wide the translation tab's input and results run, as
// the reading page does.
const resultsWidth float32 = 720

// resultsView is the input at the top and the translations under it, newest
// first.
func (a *app) resultsView(c *ui.Context, pal palette) {
	a.mu.Lock()
	items := make([]*item, len(a.items))
	copy(items, a.items)
	a.mu.Unlock()

	ui.Column(c).Grow(1).Children(func() {
		a.composer(c, pal)
		a.queueChip(c, pal)
		scroll := ui.Scroll(c).Grow(1).TrackScroll(&a.scroll)
		if a.scrollTop {
			// A new block goes to the top, as the page scrolled to it.
			a.scrollTop = false
			a.scroll.Y = 0
		}
		scroll.Children(func() {
			ui.Column(c).Padding(2, 20, 12, 20).Gap(28).Children(func() {
				ui.Column(c).MaxWidth(resultsWidth).AlignSelf(ui.Center).FillWidth().Children(func() {
					a.permissionBanner(c, pal)
					if len(items) == 0 {
						a.emptyState(c, pal)
						return
					}
					for i, it := range items {
						a.translationBlock(c, pal, it, i)
					}
				})
			})
		})
	})
}

// permissionBanner says so when the app cannot read other apps' text, which
// is what makes a selection do nothing.
func (a *app) permissionBanner(c *ui.Context, pal palette) {
	if a.desktop == nil || a.desktop.Trusted(desktopAccessibility) {
		return
	}
	// A narrow window wraps the buttons under the text rather than pushing
	// them out of the window.
	ui.Column(c).Gap(8).Margin(0, 0, 16, 0).
		Padding(10, 14).Radius(10).
		Background(pal.orange.Alpha(0.10)).
		Border(1, pal.orangeBorder.Alpha(0.6)).
		Children(func() {
			ui.Text(c, "划词与写作辅助需要「辅助功能」权限，截图翻译需要「屏幕录制」权限。").
				FontSize(12).TextColor(pal.orange)
			ui.Row(c).Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
				if ui.Button(c, "去授权").Clicked() {
					a.showPermissionGuide(desktopAccessibility)
				}
				if ui.Button(c, "打开设置页").Clicked() {
					a.showSettings()
				}
			})
		})
}

// emptyState is the hint shown before the first translation.
func (a *app) emptyState(c *ui.Context, pal palette) {
	ui.Column(c).Padding(60, 20).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, "在上面输入英文，或在任何应用里划词").
			FontSize(14).TextColor(pal.muted).TextAlign(ui.Center)
		ui.Text(c, "结果会出现在这里，也会存进「阅读」").
			FontSize(14).TextColor(pal.muted).TextAlign(ui.Center)
		ui.Spacer(c).Height(6)
		if ui.Button(c, "看看流式效果").Clicked() {
			a.startDemo()
		}
	})
}

func (a *app) placeholder(c *ui.Context, pal palette, icon *ui.SVG, title, hint string) {
	ui.Column(c).Fill().Padding(80, 20).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, icon).FontSize(48).TextColor(pal.muted.Alpha(0.3))
		ui.Text(c, title).FontSize(16).TextColor(pal.muted).TextAlign(ui.Center)
		ui.Text(c, hint).FontSize(13).TextColor(pal.muted).TextAlign(ui.Center)
	})
}

// translationBlock is one translation: its source line and the cards of its
// sentences, separated from the next by a hairline, as .trans-block was.
func (a *app) translationBlock(c *ui.Context, pal palette, it *item, index int) {
	ui.Column(c).Gap(6).Padding(10, 0, 24, 0).
		BorderWidth(0, 0, 1, 0).BorderColor(pal.border).
		Children(func() {
			// The header of a block: the time it started and, at the far end
			// of the line, how far the translation has got while it runs and
			// the way to ask again once it is done, in the same place. The row
			// keeps one height throughout, so nothing under it moves when the
			// translation ends.
			ui.Row(c).Gap(6).AlignItems(ui.Center).Height(24).Children(func() {
				ui.Text(c, it.Started.Format("15:04:05")).FontSize(12).TextColor(pal.muted)
				sourceChip(c, pal, it)
				ui.Spacer(c)
				if label, col, busy := a.blockProgress(pal, it); busy {
					progress := ui.Row(c.Key(fmt.Sprintf("progress-%d", it.ID))).AlignItems(ui.Center).Gap(6).Shrink(0)
					progress.Transition(ui.ElementTransition{
						Duration: 300 * time.Millisecond,
						// Only the fade: a row that animated its size laid
						// its label out narrower while it grew to the new
						// words, and 句 wrapped out of the header.
						Colors: true,
						Exit:   &ui.Motion{Opacity: 0},
					})
					progress.Children(func() {
						spinnerRing(c, pal)
						ui.Text(c, label).FontSize(11).TextColor(col).Shrink(0)
					})
				}
				if it.Kind == kindTranslation && it.Status == "done" && it.Text != "" {
					btn := ui.Row(c).Padding(3, 6).Radius(5).AlignItems(ui.Center).
						Cursor(ui.CursorPointer).Opacity(0.4).Tooltip("重新翻译").Label("重新翻译")
					if btn.Hovered() {
						btn.Opacity(1).Background(pal.text.Alpha(0.05))
					}
					btn.Children(func() {
						ui.Icon(c, iconArrowRepeat).FontSize(11).TextColor(pal.muted)
					})
					if btn.Clicked() {
						a.enqueue(it.Text, "retranslate")
					}
				}
			})

			if it.Kind == kindWord {
				a.wordCard(c, pal, it)
				return
			}

			for ci, part := range it.cards {
				a.sentenceCard(c, pal, it, part, ci)
			}
			if it.Note != "" {
				ui.Text(c, it.Note).FontSize(12).LineHeight(1.5).
					TextColor(pal.muted).Selectable().PaddingStart(4)
			}
			if it.Status == "error" && it.Err != "" {
				// The message wraps inside the card, whatever its length: a
				// provider's JSON error used to run off the window.
				ui.Column(c).Padding(8, 12).Radius(10).
					Background(pal.orange.Alpha(0.08)).
					Border(1, pal.orangeBorder.Alpha(0.5)).
					Children(func() {
						ui.Text(c, it.Err).FontSize(12).LineHeight(1.5).
							TextColor(pal.orange).Selectable()
					})
			}
		})
}

// blockProgress is what a block's header says while it runs: which sentence
// of how many the model is on, or that it is trying again after the
// connection dropped. busy is false once it ended.
func (a *app) blockProgress(pal palette, it *item) (label string, col ui.Color, busy bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if it.Status != "loading" {
		return "", col, false
	}
	if it.retrying {
		return "连接断开，正在重试…", pal.orange, true
	}
	if it.analyzing {
		return "语法分析中…", pal.muted.Alpha(0.8), true
	}
	label, col = "翻译中…", pal.muted.Alpha(0.8)
	if it.Kind != kindTranslation {
		return "查询中…", col, true
	}
	done, total := cardRowCount(it.Text, it.cards)
	if total > 1 {
		label = fmt.Sprintf("翻译中 · 第 %d/%d 句", done, total)
	}
	return label, col, true
}

// spinnerRing is the small spinner the page put beside a block's time: a ring
// with a coloured arc turning round it, 10 DIPs across.
func spinnerRing(c *ui.Context, pal palette) {
	ring := ui.Box(c).Size(10, 10)
	angle := ring.Loop("spin", 700*time.Millisecond, ui.Linear) * 2 * math.Pi
	ring.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		dot := func(a, radius, size float32, col ui.Color) {
			x := cx + radius*float32(math.Cos(float64(a))) - size/2
			y := cy + radius*float32(math.Sin(float64(a))) - size/2
			p.Fill(ui.Rect{X: x, Y: y, W: size, H: size}, col, size/2)
		}
		// The ring itself.
		for i := 0; i < 24; i++ {
			dot(float32(i)/24*2*math.Pi, 4.2, 1.3, pal.muted.Alpha(0.45))
		}
		// The arc that turns: eight dots fading behind the head.
		for i := 0; i < 8; i++ {
			a := angle - float32(i)*0.16
			dot(a, 4.2, 1.5, pal.primary.Alpha(1-float32(i)/8))
		}
	})
}

// queueChip is the pill the page floated over the results while translations
// ran: a pulsing dot, how many wait behind the first, and a way to stop them.
func (a *app) queueChip(c *ui.Context, pal palette) {
	a.mu.Lock()
	running := len(a.cancels)
	a.mu.Unlock()
	if running == 0 {
		return
	}

	chip := ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(5, 14).Radius(20).
		Background(pal.bg).Border(1, pal.border).
		Shadow(0, 4, 16, 0, ui.RGBA(44, 42, 37, 0.08)).
		Absolute().Top(14).Right(12)
	chip.Children(func() {
		dot := ui.Box(c).Size(6, 6).Radius(3).Background(pal.primary)
		pulse := dot.Loop("pulse", 1200*time.Millisecond, ui.EaseInOut)
		dot.Opacity(0.45 + 0.55*pulse)

		text := "正在翻译..."
		if running > 1 {
			text = fmt.Sprintf("正在翻译... 队列中 %d 项", running-1)
		}
		ui.Text(c, text).FontSize(12).TextColor(pal.muted)

		stop := ui.Box(c).Size(16, 16).Center().Cursor(ui.CursorPointer)
		stop.Children(func() {
			ui.Text(c, "×").FontSize(14).TextColor(pal.muted)
		})
		stop.Tooltip("停止翻译")
		if stop.Clicked() {
			a.cancelAll()
		}
	})
}

// sourceChip is the small label beside a block's time that says where it came
// from: typed here, a selection in which app, a capture.
func sourceChip(c *ui.Context, pal palette, it *item) {
	label := sourceLabel(it)
	if label == "" {
		return
	}
	fg, bg := pal.muted, pal.secondaryBtn
	if it.Source == sourceInput {
		fg, bg = pal.primary, pal.primary.Alpha(0.12)
	}
	ui.Box(c).Padding(1, 7).Radius(4).Background(bg).Shrink(0).Children(func() {
		ui.Text(c, label).FontSize(11).TextColor(fg).SingleLine()
	})
}
