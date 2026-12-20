package main

import (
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
	// At is where the pointer let the selection go, in screen points, and
	// From where it pressed to start it; the bar shows at the bottom right of
	// whichever of the two ends the selection. HasPoint and HasFrom are false when they are not known.
	At       mygo.Point
	HasPoint bool
	From     mygo.Point
	HasFrom  bool
	// Source is where the text came from, as the history records it:
	// "ocr", "paste", "popclip", or "" for a selection.
	Source string
}

// source is the history's name for where the selection came from.
func (s barSelection) source() string {
	if s.Source == "" {
		return "selection"
	}
	return s.Source
}

const (
	// barGestureWindow is how long after a selection gesture — a drag, a
	// double click — the selection it made may still bring the bar up. A
	// selection without one, such as the same text seen again after
	// switching back to an app, does not.
	barGestureWindow = 1500 * time.Millisecond
	// barLinger is how long the bar stays while the pointer is away from it.
	barLinger = 8 * time.Second

	// The bar's layout, in points: a capsule of round icon buttons, all of
	// one size, so that the pointer can be placed over them without the view
	// (see barSlots). The look is the one picked on the sample page: thin
	// icons only, the system accent filling the button under the pointer,
	// no border but the window's shadow.
	barPad     = 4
	barButtonW = 28
	barGap     = 2
	barIconPt  = 14
	barHeight  = barButtonW + 2*barPad

	// barLineHalf is about half a line of text: the pointer that selected
	// lets go in the middle of a line. The bar sits barOffsetX right of where
	// the selection ends and barClearance under that line, as picked on the
	// sample page.
	barLineHalf  = 11
	barOffsetX   = 4
	barClearance = 6
	// barCopiedFor is how long 已复制 shows before the bar goes.
	barCopiedFor = 600 * time.Millisecond
)

// selectionBarEnabled reports whether a selection in another app shows the
// bar, rather than opening the result card at once.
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
	a.barHover, a.barPress, a.barCopied = -1, -1, false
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
	if a.cardPressed() {
		return true
	}
	if a.currentBar() == nil {
		return false
	}
	if a.pointerOnBar() {
		return true
	}
	a.hideFloatBar()
	return false
}

// tickFloatBar runs with the pointer watch while the bar or the card shows,
// whether or not monitoring is on: the bar goes when the app
// the text was selected in is no longer in front, or when it has waited a
// while without the pointer coming to it.
func (a *app) tickFloatBar(front int) {
	a.mu.Lock()
	sel := a.bar
	shown := a.barShownAt
	a.mu.Unlock()
	a.tickResultCard(front)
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

// barSlot is where one button of the bar sits, from the bar's left edge.
type barSlot struct{ X, W int }

// barSlots lays the bar out: one round button for each action. The view and
// the pointer tracking both go by it. The bar has no close mark: a press
// anywhere else, switching apps or leaving it alone takes it away.
func barSlots(sel barSelection) []barSlot {
	n := len(barActionsFor(sel))
	slots := make([]barSlot, 0, n)
	x := barPad
	for i := 0; i < n; i++ {
		slots = append(slots, barSlot{X: x, W: barButtonW})
		x += barButtonW + barGap
	}
	return slots
}

// barWidth is the width of the bar for a selection.
func barWidth(sel barSelection) int {
	slots := barSlots(sel)
	last := slots[len(slots)-1]
	return last.X + last.W + barPad
}

// barSlotAt is the button under a point of the bar, or -1.
func barSlotAt(sel barSelection, x, y int) int {
	if y < barPad || y >= barPad+barButtonW {
		return -1
	}
	for i, s := range barSlots(sel) {
		if x >= s.X && x < s.X+s.W {
			return i
		}
	}
	return -1
}

// trackBarPointer runs with the pointer watch while the bar shows.
// The bar is a panel of an app that stays in the background, and the system
// tells such a panel nothing of the pointer moving over it: the bar keeps
// its hover and press looks from where the pointer is instead.
func (a *app) trackBarPointer(down bool) {
	a.mu.Lock()
	sel, win := a.bar, a.barWin
	hover, press := a.barHover, a.barPress
	a.mu.Unlock()
	if sel == nil || win == nil || win.IsDestroyed() || !win.IsVisible() {
		return
	}
	p, ok := a.cursorPoint()
	if !ok {
		return
	}
	b := win.Bounds()
	over := barSlotAt(*sel, p.X-b.X, p.Y-b.Y)
	pressed := -1
	if down {
		pressed = over
	}
	if over == hover && pressed == press {
		return
	}
	a.mu.Lock()
	a.barHover, a.barPress = over, pressed
	a.mu.Unlock()
	win.Invalidate()
}

// barAction is one button of the bar: its icon, and the name that its
// tooltip and the accessibility label give it.
type barAction struct {
	label, tip string
	icon       *ui.SVG
	run        func(a *app, c *ui.Context, sel barSelection) (keep bool)
}

// barActionsFor is what the bar offers for a selection, the likeliest first:
// a word is looked up, a phrase of up to phraseLookupWords words translated
// or looked up as an entry, anything longer translated.
func barActionsFor(sel barSelection) []barAction {
	lookup := barAction{
		label: "查词", tip: "查词典", icon: lineIconBook,
		run: func(a *app, _ *ui.Context, sel barSelection) bool {
			a.openResultCard(sel, true)
			return false
		},
	}
	translate := barAction{
		label: "翻译", tip: "翻译选中的文字", icon: lineIconTranslate,
		run: func(a *app, _ *ui.Context, sel barSelection) bool {
			a.openResultCard(sel, wordRe.MatchString(sel.Text))
			return false
		},
	}
	var actions []barAction
	switch n := len(strings.Fields(sel.Text)); {
	case n == 1 && wordRe.MatchString(sel.Text):
		actions = []barAction{lookup}
	case n > 1 && n <= phraseLookupWords:
		actions = []barAction{translate, lookup}
	default:
		actions = []barAction{translate}
	}
	actions = append(actions,
		barAction{
			label: "朗读", tip: "朗读选中的文字", icon: lineIconSpeaker,
			run: func(a *app, _ *ui.Context, sel barSelection) bool {
				a.pronounce(wordResult{Word: sel.Text})
				return true
			},
		},
		barAction{
			label: "复制", tip: "复制选中的文字", icon: lineIconCopy,
			run: func(a *app, c *ui.Context, sel barSelection) bool {
				c.Services().WriteClipboard(sel.Text)
				a.showCopied(sel)
				return true
			},
		},
	)
	return actions
}

// showCopied shows 已复制 on the bar for a moment, then takes the bar away,
// unless another selection has taken its place by then.
func (a *app) showCopied(sel barSelection) {
	a.mu.Lock()
	a.barCopied = true
	win := a.barWin
	a.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Invalidate()
	}
	time.AfterFunc(barCopiedFor, func() {
		if cur := a.currentBar(); cur != nil && cur.Text == sel.Text {
			a.hideFloatBar()
		}
	})
}

// barColors are the bar's own colors, the system's rather than the app's
// paper tones: a plain surface, icons in the label color, and the system
// accent under the pointer.
type barColors struct{ surface, icon, accent, pressed, onAccent ui.Color }

func barColorsFor(dark bool) barColors {
	if dark {
		accent := ui.Hex("#0A84FF")
		return barColors{
			surface:  ui.Hex("#2C2C2E"),
			icon:     ui.Hex("#F5F5F7").Alpha(0.85),
			accent:   accent,
			pressed:  accent.Mix(ui.Hex("#000000"), 0.12),
			onAccent: ui.Hex("#FFFFFF"),
		}
	}
	accent := ui.Hex("#007AFF")
	return barColors{
		surface:  ui.Hex("#FFFFFF"),
		icon:     ui.Hex("#1D1D1F").Alpha(0.85),
		accent:   accent,
		pressed:  accent.Mix(ui.Hex("#000000"), 0.12),
		onAccent: ui.Hex("#FFFFFF"),
	}
}

// floatBarView draws the bar: a round icon button for each action, the
// likeliest first.
func (a *app) floatBarView(c *ui.Context) {
	col := barColorsFor(a.dark(c))
	a.mu.Lock()
	sel := a.bar
	hover, press, copied := a.barHover, a.barPress, a.barCopied
	a.mu.Unlock()
	ui.Row(c).Fill().Gap(barGap).Padding(barPad).AlignItems(ui.Center).Background(col.surface).
		Children(func() {
			if sel == nil {
				return
			}
			for i, act := range barActionsFor(*sel) {
				icon, name := act.icon, act.label
				if copied && act.label == "复制" {
					icon, name = lineIconCheck, "已复制"
				}
				look := barLook{hover: hover == i, press: press == i}
				if floatButton(c, col, look, icon, name, act.tip) {
					if !act.run(a, c, *sel) {
						a.hideFloatBar()
					}
				}
			}
		})
}

// barLook is whether the pointer is over one button of the bar, or pressing
// it.
type barLook struct{ hover, press bool }

// floatButton is one round icon button of the bar. The pointer over it fills
// it with the accent, as a menu highlights its item.
func floatButton(c *ui.Context, col barColors, look barLook, icon *ui.SVG, name, tip string) bool {
	el := ui.Row(c).Width(barButtonW).Height(barButtonW).Shrink(0).
		AlignItems(ui.Center).Justify(ui.Center).Radius(barButtonW / 2).Cursor(ui.CursorPointer)
	fg := col.icon
	switch {
	// Only the monitor's pointer watch lights a button. The bar hides under
	// the pointer after a click and shows somewhere else next time, so the
	// window's own hover and press never see the pointer leave and would
	// keep the button that was clicked last lit.
	case look.press:
		el.Background(col.pressed)
		fg = col.onAccent
	case look.hover:
		el.Background(col.accent)
		fg = col.onAccent
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(barIconPt).TextColor(fg)
	})
	el.Tooltip(tip).Label(name)
	return el.Clicked()
}

// placeFloatBar shows the bar at the bottom right of where the selection ends,
// or over that line when there is no room under it, kept on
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
		x, y, above := barOrigin(sel, at, w, h)
		area := mygo.Screen.DisplayNearestPoint(at).WorkArea
		if y+h > area.Y+area.Height {
			y = above // no room under the selection: over its last line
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
				CornerRadius:    barHeight / 2,
				DisableResize:   true,
				DisableMinimize: true,
				DisableMaximize: true,
				BackgroundColor: "light-dark(#FFFFFF, #2C2C2E)",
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

// barOrigin is where the bar goes for a selection the pointer let go of at
// the point at: at the bottom right of where the selection ends, its top
// clear of that line. above is the top it takes over that line when there is
// no room under it.
func barOrigin(sel barSelection, at mygo.Point, w, h int) (x, y, above int) {
	end := selectionEnd(sel, at)
	x = end.X + barOffsetX
	y = end.Y + barLineHalf + barClearance
	above = end.Y - barLineHalf - barClearance - h
	return x, y, above
}

// selectionEnd is where a selection ends in reading order: where the pointer
// let go, unless it dragged backwards, up a line or leftwards on one line,
// when the selection ends where it pressed.
func selectionEnd(sel barSelection, at mygo.Point) mygo.Point {
	if !sel.HasFrom {
		return at
	}
	from := sel.From
	switch dy := from.Y - at.Y; {
	case dy > barLineHalf: // pressed on a lower line
		return from
	case dy >= -barLineHalf && from.X > at.X: // the same line, leftwards
		return from
	}
	return at
}
