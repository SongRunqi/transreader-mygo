package main

import (
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The selection bar is what selecting text in another app brings up, when the
// settings say so: a small panel beside the pointer with what to do with the
// text, in place of translating it straight away. The monitor decides when it
// shows, by the rules it already keeps — whether it is on, which apps and
// pages it watches, and which text is worth it — so the bar shows exactly
// where a selection used to translate itself.

// barSelection is a selection made in another app, waiting on the bar.
type barSelection struct {
	Text string
	App  string
	PID  int
	URL  string
	// At is where the pointer let the selection go, in screen points; the
	// bar shows just above it. HasPoint is false when it is not known.
	At       mygo.Point
	HasPoint bool
}

const (
	// barGestureWindow is how long after a selection gesture — a drag, a
	// double click — the selection it made may still bring the bar up. A
	// selection without one, such as the same text seen again after
	// switching back to an app, does not.
	barGestureWindow = 1500 * time.Millisecond
	// barLinger is how long the bar stays while the pointer is away from it.
	barLinger = 8 * time.Second

	barHeight = 40
)

// selectionBarEnabled reports whether a selection in another app shows the
// bar, rather than translating at once.
func (c *Config) selectionBarEnabled() bool { return c.SelectionAction != "auto" }

// offerSelection shows the bar for a selection made in another app.
func (a *app) offerSelection(sel barSelection) {
	sel.Text = strings.TrimSpace(sel.Text)
	if sel.Text == "" {
		return
	}
	a.mu.Lock()
	a.bar = &sel
	a.barShownAt = time.Now()
	a.mu.Unlock()
	a.placeFloatBar(sel)
}

// hideFloatBar takes the bar away.
func (a *app) hideFloatBar() {
	a.mu.Lock()
	had := a.bar != nil
	a.bar = nil
	win := a.barWin
	a.mu.Unlock()
	if had && win != nil && !win.IsDestroyed() {
		win.Hide()
	}
}

// currentBar is the selection the bar shows, or nil.
func (a *app) currentBar() *barSelection {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.bar
}

// cursorPoint is where the pointer is on screen, when the app runs.
func (a *app) cursorPoint() (mygo.Point, bool) {
	if a.win == nil {
		return mygo.Point{}, false
	}
	return mygo.Screen.CursorScreenPoint(), true
}

// pointerOnBar reports whether the pointer is over the bar.
func (a *app) pointerOnBar() bool {
	a.mu.Lock()
	win := a.barWin
	a.mu.Unlock()
	if win == nil || win.IsDestroyed() || !win.IsVisible() {
		return false
	}
	p, ok := a.cursorPoint()
	if !ok {
		return false
	}
	b := win.Bounds()
	return p.X >= b.X && p.X < b.X+b.Width && p.Y >= b.Y && p.Y < b.Y+b.Height
}

// barPressed is the mouse going down anywhere: a press away from the bar
// means the reader moved on, as a press beside a menu closes it. It reports
// whether the press was on the bar.
func (a *app) barPressed() bool {
	if a.currentBar() == nil {
		return false
	}
	if a.pointerOnBar() {
		return true
	}
	a.hideFloatBar()
	return false
}

// tickFloatBar runs with each poll of the monitor: the bar goes when the app
// the text was selected in is no longer in front, or when it has waited a
// while without the pointer coming to it.
func (a *app) tickFloatBar(front int) {
	a.mu.Lock()
	sel := a.bar
	shown := a.barShownAt
	a.mu.Unlock()
	if sel == nil {
		return
	}
	if front != 0 && sel.PID != 0 && front != sel.PID {
		a.hideFloatBar()
		return
	}
	if time.Since(shown) > barLinger && !a.pointerOnBar() {
		a.hideFloatBar()
	}
}

// barWidth is the width the bar's buttons take: a labelled button is about
// 54 points, the close mark and its rule 34, and the edges 10.
func barWidth(sel barSelection) int {
	labelled := len(barActionsFor(sel))
	return labelled*54 + 34 + 10
}

// barAction is one labelled button of the bar.
type barAction struct {
	label, tip string
	icon       *ui.SVG
	run        func(a *app, c *ui.Context, sel barSelection) (keep bool)
}

// barActionsFor is what the bar offers for a selection. A single word is
// looked up by 翻译, as the monitor did; 查词 is for a short phrase, which a
// dictionary may hold and a clause does not.
func barActionsFor(sel barSelection) []barAction {
	actions := []barAction{{
		label: "翻译", tip: "翻译选中的文字", icon: iconTranslate,
		run: func(a *app, _ *ui.Context, sel barSelection) bool {
			a.translateOffered(sel)
			return false
		},
	}}
	if n := len(strings.Fields(sel.Text)); n > 1 && n <= phraseLookupWords {
		actions = append(actions, barAction{
			label: "查词", tip: "当作词条查询", icon: iconBook,
			run: func(a *app, _ *ui.Context, sel barSelection) bool {
				a.lookUpWord(sel.Text, sel.App, sel.URL)
				a.showWindow()
				return false
			},
		})
	}
	actions = append(actions,
		barAction{
			label: "朗读", tip: "朗读选中的文字", icon: iconVolume,
			run: func(a *app, _ *ui.Context, sel barSelection) bool {
				a.pronounce(wordResult{Word: sel.Text})
				return true
			},
		},
		barAction{
			label: "复制", tip: "复制选中的文字", icon: iconClipboard,
			run: func(a *app, c *ui.Context, sel barSelection) bool {
				if a.monitor != nil {
					a.monitor.noteOwnCopy(sel.Text)
				}
				c.Services().WriteClipboard(sel.Text)
				return false
			},
		},
	)
	return actions
}

// translateOffered does what selecting the text used to do by itself: a word
// is looked up, anything longer translated. The reader asked, so a long text
// is not confirmed again, and the window comes up at once.
func (a *app) translateOffered(sel barSelection) {
	if wordRe.MatchString(sel.Text) {
		log.Printf("bar: word %q from %s", sel.Text, sel.App)
		a.lookUpWord(sel.Text, sel.App, sel.URL)
		a.showWindow()
		return
	}
	log.Printf("bar: %d chars from %s", len(sel.Text), sel.App)
	it := a.enqueue(sel.Text, "selection")
	a.noteSource(it, sel.App, sel.URL)
	a.showWindow()
}

// floatBarView draws the bar: the text's actions, and the mark that closes it.
func (a *app) floatBarView(c *ui.Context) {
	pal := paletteFor(a.dark(c))
	sel := a.currentBar()
	ui.Row(c).Fill().Gap(2).Padding(4).AlignItems(ui.Center).Background(pal.bg).
		Children(func() {
			if sel == nil {
				return
			}
			for _, act := range barActionsFor(*sel) {
				if barButton(c, pal, act.icon, act.label, act.tip) {
					if !act.run(a, c, *sel) {
						a.hideFloatBar()
					}
				}
			}
			ui.Box(c).Size(1, 16).Margin(0, 3).Background(pal.border)
			if barButton(c, pal, iconX, "", "关闭") {
				a.hideFloatBar()
			}
		})
}

// placeFloatBar shows the bar above the point the selection ended at, kept on
// the screen, making its panel the first time. It does nothing until the app
// runs.
func (a *app) placeFloatBar(sel barSelection) {
	if a.win == nil {
		return
	}
	mygo.App.WhenReady(func() {
		a.mu.Lock()
		current := a.bar
		win := a.barWin
		a.mu.Unlock()
		if current == nil || current.Text != sel.Text {
			return // taken away, or replaced, before it showed
		}

		at := sel.At
		if !sel.HasPoint {
			at = mygo.Screen.CursorScreenPoint()
		}
		w, h := barWidth(sel), barHeight
		x, y := at.X-w/2, at.Y-h-12
		area := mygo.Screen.DisplayNearestPoint(at).WorkArea
		if y < area.Y {
			y = at.Y + 20 // no room above: under the pointer
		}
		x = clampInt(x, area.X+4, area.X+area.Width-w-4)
		y = clampInt(y, area.Y+4, area.Y+area.Height-h-4)

		if win == nil || win.IsDestroyed() {
			win = mygo.NewWindow(mygo.WindowOptions{
				Title:           "TransReader 操作条",
				Width:           w,
				Height:          h,
				X:               x,
				Y:               y,
				Hidden:          true,
				Panel:           true,
				AlwaysOnTop:     true,
				Frameless:       true,
				CornerRadius:    9,
				DisableResize:   true,
				DisableMinimize: true,
				DisableMaximize: true,
				BackgroundColor: "light-dark(#FAF9F7, #1C1B19)",
				Content:         ui.View(a.floatBarView),
			})
			win.OnClose(func(e *mygo.CloseEvent) {
				a.mu.Lock()
				quitting := a.quitting
				a.mu.Unlock()
				if quitting {
					return
				}
				e.PreventDefault()
				a.hideFloatBar()
			})
			a.mu.Lock()
			a.barWin = win
			a.mu.Unlock()
		}
		win.SetSize(w, h)
		win.SetPosition(x, y)
		// Inactive: the app the text is in keeps the keyboard and its
		// selection, as a menu would leave them.
		win.ShowInactive()
		win.Invalidate()
	})
}

// clampInt keeps v within lo and hi, lo winning when they cross.
func clampInt(v, lo, hi int) int {
	if v > hi {
		v = hi
	}
	if v < lo {
		v = lo
	}
	return v
}
