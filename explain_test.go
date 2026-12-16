package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// dragAcross presses on the first word, drags to the second and lets go.
func dragAcross(t *testing.T, tt *ui.Tester, first, second string) {
	t.Helper()
	from, ok := tt.Find(first)
	if !ok {
		t.Fatalf("no word %q, texts %q", first, tt.Texts())
	}
	to, ok := tt.Find(second)
	if !ok {
		t.Fatalf("no word %q", second)
	}
	y := from.Y + from.H/2
	tt.Move(from.X+1, y)
	tt.Frame()
	tt.Press(from.X+1, y)
	tt.Frame()
	tt.Move(to.X+to.W/2, y)
	tt.Frame()
	tt.Release(to.X+to.W/2, y)
	tt.Frame()
	tt.Advance(time.Millisecond)
	tt.Frame()
}

func selectionTestApp() *app {
	a := newTestApp()
	a.items = []*item{{
		ID: 1, Kind: kindTranslation, Text: "x", Source: "paste", Status: "done",
		cards: []*cardPart{{done: true, s: Sentence{EN: "The study shows that attention works.", ZH: "研究表明注意力有效。"}}},
	}}
	return a
}

// TestDragSelectsAndShowsBar drags across two words and checks that they stay
// picked with the bar beside them, and that nothing is asked of the AI yet.
func TestDragSelectsAndShowsBar(t *testing.T) {
	a := selectionTestApp()
	tt := ui.NewTester(a.view, 900, 700)
	dragAcross(t, tt, "The", "study")

	sel := a.currentSelection()
	if sel == nil || sel.Text != "The study" || sel.From != 0 || sel.To != 1 {
		t.Fatalf("selection = %+v, texts %q", sel, tt.Texts())
	}
	a.mu.Lock()
	explaining := a.explain != nil
	a.mu.Unlock()
	if explaining {
		t.Fatal("letting go opened the explain panel by itself")
	}
	for _, want := range []string{"解释", "查词", "翻译", "朗读", "复制"} {
		if !tt.HasText(want) {
			t.Errorf("bar lacks %q: %q", want, tt.Texts())
		}
	}
}

// TestBarExplainsSelection picks a phrase and asks about it from the bar.
func TestBarExplainsSelection(t *testing.T) {
	a := selectionTestApp()
	tt := ui.NewTester(a.view, 900, 700)
	dragAcross(t, tt, "The", "study")
	if err := tt.Click("解释"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	a.mu.Lock()
	e := a.explain
	a.mu.Unlock()
	if e == nil || e.Selected != "The study" {
		t.Fatalf("explain = %+v", e)
	}
	if a.currentSelection() != nil {
		t.Error("the selection stayed after acting on it")
	}
	if tt.HasText("复制") {
		t.Errorf("the bar stayed open: %q", tt.Texts())
	}
}

// TestBarCopiesSelection copies the phrase and lets it go.
func TestBarCopiesSelection(t *testing.T) {
	a := selectionTestApp()
	tt := ui.NewTester(a.view, 900, 700)
	dragAcross(t, tt, "The", "study")
	if err := tt.Click("复制"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "The study" {
		t.Errorf("clipboard = %q", got)
	}
	if a.currentSelection() != nil {
		t.Error("the selection stayed after copying")
	}
}

// TestBarCancelAndEscape lets a selection go with the bar's close mark, and
// with Escape.
func TestBarCancelAndEscape(t *testing.T) {
	a := selectionTestApp()
	tt := ui.NewTester(a.view, 900, 700)
	dragAcross(t, tt, "The", "study")
	if err := tt.Click("取消选择"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.currentSelection() != nil || tt.HasText("复制") {
		t.Fatalf("close mark kept the selection: %q", tt.Texts())
	}

	dragAcross(t, tt, "shows", "attention")
	if sel := a.currentSelection(); sel == nil || sel.Text != "shows that attention" {
		t.Fatalf("second pick = %+v", sel)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if a.currentSelection() != nil {
		t.Fatal("Escape kept the selection")
	}
}

// TestLongSelectionOffersNoLookup leaves 查词 off a clause, which no
// dictionary holds.
func TestLongSelectionOffersNoLookup(t *testing.T) {
	a := selectionTestApp()
	tt := ui.NewTester(a.view, 900, 700)
	dragAcross(t, tt, "The", "attention")
	if sel := a.currentSelection(); sel == nil || len(strings.Fields(sel.Text)) <= phraseLookupWords {
		t.Fatalf("selection = %+v", sel)
	}
	if tt.HasText("查词") {
		t.Errorf("查词 offered for a clause: %q", tt.Texts())
	}
	if !tt.HasText("翻译") {
		t.Errorf("翻译 missing: %q", tt.Texts())
	}
}
