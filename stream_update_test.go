package main

import (
	"reflect"
	"strings"
	"testing"
)

// TestStreamedSentenceMatchesTheFinishedOne folds the demo's updates the way
// the app does, and checks that what the window showed while streaming is
// exactly the sentence that arrived at the end: same text, same tags, the same
// tree, the same tip.
func TestStreamedSentenceMatchesTheFinishedOne(t *testing.T) {
	p := &streamParser{sources: []string{"x"}}
	live := &Sentence{}
	checked := 0
	for i := 0; i < len(demoReply); i += 9 {
		end := i + 9
		if end > len(demoReply) {
			end = len(demoReply)
		}
		p.feed(demoReply[i:end], func(u StreamUpdate) {
			if u.Final == nil {
				applyUpdate(live, u)
				return
			}
			got := *live
			got.Analysis.Chunks = append([]Chunk(nil), live.Analysis.Chunks...)
			want := *u.Final
			if got.EN != want.EN {
				t.Errorf("sentence %d: streamed en %q, finished %q", checked, got.EN, want.EN)
			}
			if got.ZH != want.ZH {
				t.Errorf("sentence %d: streamed zh %q, finished %q", checked, got.ZH, want.ZH)
			}
			if got.Structure != want.Structure || got.Tense != want.Tense {
				t.Errorf("sentence %d: streamed tags %q/%q, finished %q/%q",
					checked, got.Structure, got.Tense, want.Structure, want.Tense)
			}
			// The tip streams last, so the last step may arrive with the final
			// sentence itself: what streamed is a prefix of what finished.
			if !strings.HasPrefix(want.Tip, got.Tip) {
				t.Errorf("sentence %d: streamed tip %q is no prefix of %q", checked, got.Tip, want.Tip)
			}
			if !reflect.DeepEqual(got.Analysis.Chunks, want.Analysis.Chunks) {
				t.Errorf("sentence %d: streamed tree differs from the finished one\n got: %+v\nwant: %+v",
					checked, got.Analysis.Chunks, want.Analysis.Chunks)
			}
			checked++
			live = &Sentence{} // the app starts a fresh sentence
		})
	}
	if checked != 2 {
		t.Fatalf("checked %d sentences, want 2", checked)
	}
}
