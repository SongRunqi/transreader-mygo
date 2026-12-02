package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestQueueChipShowsWhileTranslating checks the pill the page floated over
// the results: one task says it is translating, more say how many wait.
func TestQueueChipShowsWhileTranslating(t *testing.T) {
	a := newTestApp()
	if tt := ui.NewTester(a.view, 900, 700); tt.HasText("正在翻译...") {
		t.Fatal("the chip shows with nothing running")
	}

	a.cancels[1] = func() {}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("正在翻译...") {
		t.Fatalf("no chip for one task: %q", tt.Texts())
	}

	a.cancels[2] = func() {}
	tt = ui.NewTester(a.view, 900, 700)
	if !tt.HasText("正在翻译... 队列中 1 项") {
		t.Fatalf("no count for two tasks: %q", tt.Texts())
	}
}
