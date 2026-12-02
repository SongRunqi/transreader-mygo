package main

import (
	"context"
	"os"
	"testing"
)

// TestLiveWordLookup asks Youdao for a word; TR_LIVE=1 runs it, since it
// reaches the network.
func TestLiveWordLookup(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1 to reach Youdao")
	}
	cfg := loadConfig()
	client, _ := newChatClient(cfg)
	result := lookupWord(context.Background(), cfg, client, "presence")
	if result.Error != "" {
		t.Fatalf("lookup failed: %s", result.Error)
	}
	if len(result.Meanings) == 0 {
		t.Fatalf("no meanings: %+v", result)
	}
	t.Logf("phonetic=%q meanings=%d examples=%d synonyms=%v source=%s",
		result.Phonetic, len(result.Meanings), len(result.Examples), result.Synonyms, result.Source)
	for _, m := range result.Meanings {
		t.Logf("  %s — %s (%d senses)", m.Pos, m.ZH, len(m.Senses))
	}
}
