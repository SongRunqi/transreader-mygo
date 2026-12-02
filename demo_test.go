package main

import "testing"

// TestDemoStreamReportsTheSameSteps checks that the demo goes through the same
// steps a translation does: text, tags, tree pieces, tip, then sentences.
func TestDemoStreamReportsTheSameSteps(t *testing.T) {
	a := newTestApp()
	a.demoStop = make(chan struct{})
	var text, meta, tree, tip, finals int
	a.demoStream("The study shows.", func(u StreamUpdate) {
		switch {
		case u.Final != nil:
			finals++
		case u.HasEN || u.HasZH:
			text++
		case u.HasMeta:
			meta++
		case len(u.Chunks) > 0 || u.PartialChunk != nil:
			tree++
		case u.HasTip:
			tip++
		}
	})
	t.Logf("text=%d meta=%d tree=%d tip=%d finals=%d", text, meta, tree, tip, finals)
	if text == 0 || meta == 0 || tree == 0 || tip == 0 {
		t.Fatal("the demo did not stream every kind of update")
	}
	if finals != 2 {
		t.Fatalf("got %d finished sentences, want 2", finals)
	}
}
