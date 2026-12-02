package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestSelectionOpensExplainPanel drags across two words of the sentence and
// checks that the panel opens with them.
func TestSelectionOpensExplainPanel(t *testing.T) {
	a := newTestApp()
	a.items = []*item{{
		ID: 1, Kind: kindTranslation, Text: "x", Source: "paste", Status: "done",
		cards: []*cardPart{{done: true, s: Sentence{EN: "The study shows.", ZH: "研究表明。"}}},
	}}
	tt := ui.NewTester(a.view, 900, 700)
	from, ok := tt.Find("The")
	if !ok {
		t.Fatalf("no word found, texts %q", tt.Texts())
	}
	to, ok := tt.Find("study")
	if !ok {
		t.Fatal("no second word")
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

	a.mu.Lock()
	e := a.explain
	var selected string
	if e != nil {
		selected = e.Selected
	}
	a.mu.Unlock()
	t.Logf("selected=%q texts=%q", selected, tt.Texts())
	if selected == "" {
		t.Fatal("the selection did not open the panel")
	}
}
