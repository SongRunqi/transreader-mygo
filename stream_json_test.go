package main

import (
	"strings"
	"testing"
)

// TestStreamParserReportsTheWebUISteps feeds a response a piece at a time and
// checks that it reports what the page drew: the text, the tags, the tree
// pieces one by one, the tip, and then the finished sentence.
func TestStreamParserReportsTheWebUISteps(t *testing.T) {
	reply := `[{"en":"The study shows.","zh":"研究表明。","structure":"主谓宾","tense":"一般现在时",
	"analysis":{"chunks":[
		{"role":"主语","en":"The study","zh":"该研究"},
		{"role":"谓语","en":"shows","zh":"表明"},
		{"role":"宾语从句","children":[
			{"role":"引导词","en":"that","zh":"（引导词）"}
		]}
	]},"tip":"that 引导宾语从句。"}]`

	p := &streamParser{}
	var (
		sawText, sawPartial, sawMeta, sawTip bool
		chunks                               []Chunk
		finals                               int
		lastText                             string
	)
	// 3 bytes at a time: small enough to land in the middle of strings.
	for i := 0; i < len(reply); i += 3 {
		end := i + 3
		if end > len(reply) {
			end = len(reply)
		}
		p.feed(reply[i:end], func(u StreamUpdate) {
			switch {
			case u.Final != nil:
				finals++
				if len(u.Final.Analysis.Chunks) != 3 {
					t.Fatalf("final has %d chunks, want 3", len(u.Final.Analysis.Chunks))
				}
				if u.Final.Tip == "" || u.Final.Structure == "" {
					t.Fatalf("final lacks meta: %+v", u.Final)
				}
			case u.HasEN:
				sawText = true
				lastText = u.EN
			case u.HasMeta:
				sawMeta = true
			case len(u.Chunks) > 0:
				chunks = append(chunks, u.Chunks...)
			case u.PartialChunk != nil:
				// The piece being written; it is replaced by the closed one.
			case u.HasTip:
				sawTip = true
			}
			if u.HasEN && u.HasZH && u.EN == "The study shows." {
				sawPartial = true
			}
		})
	}

	if finals != 1 {
		t.Fatalf("got %d final sentences, want 1", finals)
	}
	if !sawText || !strings.HasPrefix("The study shows.", lastText) && lastText != "The study shows." {
		t.Errorf("no streamed en, last %q", lastText)
	}
	if !sawMeta {
		t.Error("no streamed meta")
	}
	if !sawPartial {
		t.Error("en and zh were never reported together")
	}
	if len(chunks) != 3 {
		t.Errorf("got %d closed chunks, want 3", len(chunks))
	}
	if !sawTip {
		t.Error("no streamed tip")
	}
}

// TestExtractPartialStringHandlesNesting checks that a nested field of the
// same name is not read as the top-level one.
func TestExtractPartialStringHandlesNesting(t *testing.T) {
	buf := `{"analysis":{"chunks":[{"role":"主语","en":"nested","zh":"嵌"}]},"en":"top level`
	en, done := extractPartialString(buf, "en")
	val := "<nil>"
	if en != nil {
		val = *en
	}
	if en == nil || val != "top level" || done {
		t.Fatalf("extractPartialString = %q, done=%v", val, done)
	}
}

// TestArraySpansFindsTheOpenTail checks that the piece being written is
// reported so it can be drawn while it grows.
func TestArraySpansFindsTheOpenTail(t *testing.T) {
	buf := `{"analysis":{"chunks":[{"role":"主语","en":"a","zh":"甲"},{"role":"谓语","en":"b`
	spans, open := arraySpans(buf, "chunks")
	if len(spans) != 1 {
		t.Fatalf("got %d closed spans, want 1", len(spans))
	}
	if open < 0 {
		t.Fatal("no open tail")
	}
	pc := extractPartialChunk(buf, 1)
	if pc == nil || pc.Role != "谓语" || pc.EN != "b" {
		t.Fatalf("partial chunk = %+v", pc)
	}
}
