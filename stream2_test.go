package main

import (
	"context"
	"os"
	"testing"
	"time"

	"transreader-go/internal/config"
)

// TestLiveStreamLong prints the event timeline for a paragraph, which is what
// makes a stream feel live or not.
func TestLiveStreamLong(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1")
	}
	const text = `The study shows that attention mechanisms, which were first proposed for translation, have become essential for most NLP tasks. ` +
		`The encoder processes the input, while the decoder generates the output. ` +
		`Training such models requires a large amount of data and compute, and the results improve with scale.`
	cfg := config.Load()
	client, _ := newChatClient(cfg)
	start := time.Now()
	last := time.Duration(0)
	var partials, completes int
	chunksSeen, tipSeen := 0, 0
	err := translateStream(context.Background(), cfg, client, text, func(u StreamUpdate) {
		el := time.Since(start)
		gap := el - last
		switch {
		case u.Final != nil:
			completes++
			last = el
			t.Logf("+%6v (gap %5v) COMPLETE #%d en=%.40q chunks=%d", el.Round(time.Millisecond), gap.Round(time.Millisecond), completes, u.Final.EN, len(u.Final.Analysis.Chunks))
		case u.HasEN || u.HasZH:
			partials++
			last = el
			if partials <= 2 {
				t.Logf("+%6v (gap %5v) text en=%.30q zh=%.20q", el.Round(time.Millisecond), gap.Round(time.Millisecond), u.EN, u.ZH)
			}
		case len(u.Chunks) > 0 || u.PartialChunk != nil:
			chunksSeen++
			last = el
			if chunksSeen <= 6 {
				label := ""
				if len(u.Chunks) > 0 {
					label = u.Chunks[0].Role + " " + u.Chunks[0].EN
				} else {
					label = "…" + u.PartialChunk.Role + " " + u.PartialChunk.EN
				}
				t.Logf("+%6v (gap %5v) TREE #%d %q", el.Round(time.Millisecond), gap.Round(time.Millisecond), chunksSeen, truncate(label, 40))
			}
		case u.HasTip:
			tipSeen++
			last = el
			if tipSeen <= 2 || u.TipDone {
				t.Logf("+%6v (gap %5v) TIP done=%v %.40q", el.Round(time.Millisecond), gap.Round(time.Millisecond), u.TipDone, u.Tip)
			}
		case u.HasMeta:
			last = el
			t.Logf("+%6v (gap %5v) META %q %q", el.Round(time.Millisecond), gap.Round(time.Millisecond), u.Structure, u.Tense)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("text updates=%d tree updates=%d completes=%d total=%v", partials, chunksSeen, completes, time.Since(start).Round(time.Millisecond))
}
