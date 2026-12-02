package main

import "testing"

// TestNestedChunksStream checks that a branch of the tree streams its children
// one by one, as the page did, instead of arriving whole when the sentence
// closes: the piece being written carries the children that closed and the one
// still open.
func TestNestedChunksStream(t *testing.T) {
	p := &streamParser{sources: []string{"x"}}
	sawBranch := false
	var maxChildren int
	for i := 0; i < len(demoReply); i += 9 {
		end := i + 9
		if end > len(demoReply) {
			end = len(demoReply)
		}
		p.feed(demoReply[i:end], func(u StreamUpdate) {
			pc := u.PartialChunk
			if pc == nil {
				return
			}
			if len(pc.Children) > 0 {
				sawBranch = true
				if len(pc.Children) > maxChildren {
					maxChildren = len(pc.Children)
				}
				t.Logf("branch %q with %d children, last %q", pc.Role, len(pc.Children), pc.Children[len(pc.Children)-1].Role)
			}
		})
	}
	if !sawBranch {
		t.Fatal("a branch never streamed its children")
	}
	if maxChildren < 3 {
		t.Fatalf("the branch showed at most %d children at once", maxChildren)
	}
}
