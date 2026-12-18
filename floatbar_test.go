package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"transreader-go/modules/desktop"
)

// barMonitor is a monitor in bar mode over a fake app with text selected.
func barMonitor(text string) (*app, *monitor) {
	a := newApp(loadConfig())
	a.cfg.ClipboardTranslateEnabled = false
	a.cfg.SelectionAction = "bar"
	a.cfg.AppFilterMode = "include"
	a.cfg.IncludedApps = nil
	a.cfg.ExcludedURLs = nil
	sys := &fakeDesktop{
		app:  desktop.App{PID: 7, Name: "Safari"},
		text: desktop.Text{Value: text, Role: "AXWebArea"},
	}
	m := newMonitor(a, sys)
	m.lastApp = "Safari" // the first poll after a switch only records the app
	return a, m
}

// TestBarOffersSelection checks that a selection made with the pointer brings
// the bar up with the text, and translates nothing by itself.
func TestBarOffersSelection(t *testing.T) {
	a, m := barMonitor("The study shows that attention works.")
	m.gestureAt = time.Now()

	m.poll()

	sel := a.currentBar()
	if sel == nil || sel.Text != "The study shows that attention works." || sel.App != "Safari" || sel.PID != 7 {
		t.Fatalf("bar = %+v", sel)
	}
	if len(a.items) != 0 {
		t.Errorf("items = %d, want nothing translated before the reader asks", len(a.items))
	}
}

// TestBarNeedsAGesture keeps text that was selected all along from bringing
// the bar up: only a selection just made does.
func TestBarNeedsAGesture(t *testing.T) {
	a, m := barMonitor("The study shows that attention works.")
	m.gestureAt = time.Now().Add(-5 * time.Second)

	m.poll()

	if sel := a.currentBar(); sel != nil {
		t.Fatalf("bar = %+v, want none without a gesture", sel)
	}
}

// TestBarFollowsTheMonitorRules keeps the bar to where the monitor works: an
// excluded app, or text that is not English, brings nothing up.
func TestBarFollowsTheMonitorRules(t *testing.T) {
	a, m := barMonitor("The study shows that attention works.")
	a.cfg.AppFilterMode = "exclude"
	a.cfg.ExcludedApps = []string{"Safari"}
	m.gestureAt = time.Now()
	m.poll()
	if sel := a.currentBar(); sel != nil {
		t.Errorf("bar in an excluded app: %+v", sel)
	}

	a, m = barMonitor("这是一段中文，不是英文")
	m.gestureAt = time.Now()
	m.poll()
	if sel := a.currentBar(); sel != nil {
		t.Errorf("bar for Chinese text: %+v", sel)
	}
}

// TestBarReselectSameText brings the bar back for the same text selected
// again, and not for the same selection seen on the next poll.
func TestBarReselectSameText(t *testing.T) {
	a, m := barMonitor("attention works")
	m.gestureAt = time.Now()
	m.poll()
	if a.currentBar() == nil {
		t.Fatal("no bar")
	}
	a.hideFloatBar()

	m.poll() // the same selection, no new gesture
	if sel := a.currentBar(); sel != nil {
		t.Fatalf("bar came back without a new gesture: %+v", sel)
	}

	time.Sleep(2 * time.Millisecond)
	m.gestureAt = time.Now()
	m.poll()
	if a.currentBar() == nil {
		t.Fatal("selecting the same text again brought no bar")
	}
}

// TestBarLeavesWithTheApp takes the bar away when another app comes in front.
func TestBarLeavesWithTheApp(t *testing.T) {
	a, m := barMonitor("attention works")
	m.gestureAt = time.Now()
	m.poll()
	if a.currentBar() == nil {
		t.Fatal("no bar")
	}
	a.tickFloatBar(7)
	if a.currentBar() == nil {
		t.Fatal("the bar left while its app was still in front")
	}
	a.tickFloatBar(99)
	if a.currentBar() != nil {
		t.Fatal("the bar stayed after another app came in front")
	}
}

// TestFloatBarButtons checks what the bar offers: 查词 for a short phrase
// only, and copying puts the text on the clipboard and closes the bar.
func TestFloatBarButtons(t *testing.T) {
	a := newApp(loadConfig())
	a.offerSelection(barSelection{Text: "attention works", App: "Safari", PID: 7})
	sel := *a.currentBar()
	tt := ui.NewTester(a.floatBarView, barWidth(sel), barHeight)
	for _, want := range []string{"翻译", "查词", "朗读", "复制"} {
		if !tt.HasText(want) {
			t.Errorf("bar lacks %q: %q", want, tt.Texts())
		}
	}
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "attention works" {
		t.Errorf("clipboard = %q", got)
	}
	if !tt.HasText("已复制") {
		t.Errorf("no 已复制 after copying: %q", tt.Texts())
	}
	deadline := time.Now().Add(2 * time.Second)
	for a.currentBar() != nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if a.currentBar() != nil {
		t.Error("the bar stayed after copying")
	}

	a.offerSelection(barSelection{Text: "presence", App: "Safari", PID: 7})
	tt.Frame()
	if !tt.HasText("查词") || tt.HasText("翻译") {
		t.Errorf("one word should be looked up, not translated: %q", tt.Texts())
	}
	a.offerSelection(barSelection{Text: "The study shows that attention works.", App: "Safari", PID: 7})
	tt.Frame()
	if tt.HasText("查词") || !tt.HasText("翻译") {
		t.Errorf("a sentence should be translated, not looked up: %q", tt.Texts())
	}
	if tt.HasText("关闭") {
		t.Errorf("the bar has no close mark now: %q", tt.Texts())
	}
}

func TestBarLayout(t *testing.T) {
	sel := barSelection{Text: "attention works"} // 翻译 查词 朗读 复制
	slots := barSlots(sel)
	if len(slots) != 4 {
		t.Fatalf("slots = %+v", slots)
	}
	mid := func(s barSlot) int { return s.X + s.W/2 }
	for i, s := range slots {
		if s.W != barButtonW {
			t.Errorf("slot %d is %d wide, not round", i, s.W)
		}
		if got := barSlotAt(sel, mid(s), barHeight/2); got != i {
			t.Errorf("slot %d: hit %d", i, got)
		}
	}
	if got := barSlotAt(sel, slots[0].X+slots[0].W+barGap/2, barHeight/2); got != -1 {
		t.Errorf("the gap hit %d", got)
	}
	if got := barSlotAt(sel, mid(slots[0]), 1); got != -1 {
		t.Errorf("the edge hit %d", got)
	}
	if w := barWidth(sel); w != slots[3].X+slots[3].W+barPad {
		t.Errorf("width = %d", w)
	}
	if one := barWidth(barSelection{Text: "presence"}); one != barPad*2+barButtonW*3+barGap*2 {
		t.Errorf("a word's bar is %d wide", one)
	}
}

// TestBarHoverFillsWithTheAccent draws the bar with the pointer over its
// second button, in light and dark, and finds the system accent there and the
// plain surface on the first.
func TestBarHoverFillsWithTheAccent(t *testing.T) {
	for _, dark := range []bool{false, true} {
		a := newApp(loadConfig())
		a.offerSelection(barSelection{Text: "attention works", App: "Safari", PID: 7})
		sel := *a.currentBar()
		a.mu.Lock()
		a.barHover = 1
		a.mu.Unlock()
		tt := ui.NewTester(a.floatBarView, barWidth(sel), barHeight)
		tt.SetDark(dark)
		tt.Frame()
		col := barColorsFor(dark)
		img := tt.Image()
		sx := float32(img.Bounds().Dx()) / float32(barWidth(sel))
		at := func(x, y int) ui.Color {
			c := img.RGBAAt(int(float32(x)*sx), int(float32(y)*sx))
			return ui.RGB(c.R, c.G, c.B)
		}
		slots := barSlots(sel)
		y := barHeight / 2
		near := func(a, b ui.Color) bool {
			d := func(x, y uint8) int {
				if x > y {
					return int(x - y)
				}
				return int(y - x)
			}
			return d(a.R, b.R) < 12 && d(a.G, b.G) < 12 && d(a.B, b.B) < 12
		}
		if got := at(slots[1].X+4, y); !near(got, col.accent) {
			t.Errorf("dark=%v: hovered button is %v, not the accent %v", dark, got, col.accent)
		}
		if got := at(slots[0].X+4, y); !near(got, col.surface) {
			t.Errorf("dark=%v: resting button is %v, not the surface %v", dark, got, col.surface)
		}
	}
}

// TestBarLightsNoButtonTheWindowStillThinksHovered: after a click the bar
// hides under the pointer, so its window last saw the pointer over the button
// that was clicked. Shown again for a new selection with the pointer away,
// no button may be lit.
func TestBarLightsNoButtonTheWindowStillThinksHovered(t *testing.T) {
	a := newApp(loadConfig())
	a.offerSelection(barSelection{Text: "attention works", App: "Safari", PID: 7})
	sel := *a.currentBar()
	slots := barSlots(sel)
	tt := ui.NewTester(a.floatBarView, barWidth(sel), barHeight)
	tt.Move(float32(slots[0].X+slots[0].W/2), float32(barHeight/2))
	tt.Frame()
	a.offerSelection(barSelection{Text: "attention works", App: "Safari", PID: 7})
	tt.Frame()
	col := barColorsFor(false)
	img := tt.Image()
	sx := float32(img.Bounds().Dx()) / float32(barWidth(sel))
	c := img.RGBAAt(int(float32(slots[0].X+4)*sx), int(float32(barHeight/2)*sx))
	got := ui.RGB(c.R, c.G, c.B)
	if got == col.accent || got == col.pressed {
		t.Fatalf("the first button is lit (%v) with the pointer away", got)
	}
}

func TestBarClearsTheSelection(t *testing.T) {
	sel := barSelection{
		From: mygo.Point{X: 200, Y: 300}, HasFrom: true,
	}
	at := mygo.Point{X: 400, Y: 360} // dragged down two lines
	x, y, above := barOrigin(sel, at, 100, barHeight)
	if x != 400+barOffsetX {
		t.Errorf("x = %d, want just right of where it ended", x)
	}
	if y < 360+barLineHalf {
		t.Errorf("top %d covers the last line (bottom about %d)", y, 360+barLineHalf)
	}
	if y != 360+barLineHalf+barClearance {
		t.Errorf("y = %d, want %d under the last line", y, 360+barLineHalf+barClearance)
	}
	if above+barHeight > 360-barLineHalf {
		t.Errorf("above = %d covers the last line", above)
	}

	// Dragged upwards: the selection ends where it pressed.
	sel.From = mygo.Point{X: 400, Y: 360}
	x2, y2, _ := barOrigin(sel, mygo.Point{X: 200, Y: 300}, 100, barHeight)
	if x2 != x || y2 != y {
		t.Errorf("upward drag: at %d,%d, want %d,%d", x2, y2, x, y)
	}

	// Leftwards on one line: the right end is where it pressed.
	sel.From = mygo.Point{X: 400, Y: 302}
	x3, y3, _ := barOrigin(sel, mygo.Point{X: 200, Y: 300}, 100, barHeight)
	if x3 != 400+barOffsetX || y3 != 302+barLineHalf+barClearance {
		t.Errorf("leftward drag: at %d,%d", x3, y3)
	}

	// A double click: only where it let go is known.
	x4, y4, _ := barOrigin(barSelection{}, mygo.Point{X: 250, Y: 120}, 100, barHeight)
	if x4 != 250+barOffsetX || y4 != 120+barLineHalf+barClearance {
		t.Errorf("double click: at %d,%d", x4, y4)
	}
}

// TestQuickDragIsAGesture counts a fast flick across words as a selection,
// and a plain click on the same spot as none.
func TestQuickDragIsAGesture(t *testing.T) {
	press := func(m *monitor, sys *fakeDesktop, from, to mygo.Point) {
		at := from
		m.pointer = func() (mygo.Point, bool) { return at, true }
		sys.mouseDown = true
		m.watchMouse()
		at = to
		sys.mouseDown = false
		m.watchMouse() // released at once: well under the 300 ms of a slow drag
	}

	a, m := barMonitor("The study shows that attention works.")
	sys := m.desktop.(*fakeDesktop)
	press(m, sys, mygo.Point{X: 100, Y: 200}, mygo.Point{X: 160, Y: 202})
	m.poll()
	sel := a.currentBar()
	if sel == nil {
		t.Fatal("no bar after a quick drag")
	}
	if !sel.HasPoint || sel.At != (mygo.Point{X: 160, Y: 202}) {
		t.Errorf("bar at %+v (known %v), want where the drag ended", sel.At, sel.HasPoint)
	}

	a, m = barMonitor("The study shows that attention works.")
	sys = m.desktop.(*fakeDesktop)
	press(m, sys, mygo.Point{X: 100, Y: 200}, mygo.Point{X: 101, Y: 200})
	m.poll()
	if sel := a.currentBar(); sel != nil {
		t.Errorf("bar after a plain click: %+v", sel)
	}
}

// TestStatusSaysWhyNoBar names why a selection brought nothing up.
func TestStatusSaysWhyNoBar(t *testing.T) {
	a, m := barMonitor("这是一段中文，不是英文")
	a.monitor = m
	m.gestureAt = time.Now()
	m.poll()
	if r := a.statusReport(); r.LastDecision != "不是英文" || r.SelectionAction != "bar" || r.BarShowing {
		t.Errorf("status = %q %q %v", r.LastDecision, r.SelectionAction, r.BarShowing)
	}
}
