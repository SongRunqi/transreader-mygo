package main

import (
	"context"
	"os"
	"testing"

	"transreader-go/internal/config"
)

// TestLiveWordLookup asks Youdao for a word; TR_LIVE=1 runs it, since it
// reaches the network.
func TestLiveWordLookup(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1 to reach Youdao")
	}
	cfg := config.Load()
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

// TestParseYoudaoRejectsAnotherWord covers the answer Youdao sometimes gives:
// an entry for some other word entirely, which would otherwise be shown under
// the word the reader asked about.
func TestParseYoudaoRejectsAnotherWord(t *testing.T) {
	data := map[string]any{
		"input":  "taffy",
		"simple": map[string]any{"word": []any{map[string]any{"usphone": "ˈtæfi"}}},
	}
	if result, ok := parseYoudao("blast", data); ok {
		t.Fatalf("kept another word's entry: %+v", result)
	}
}

func TestParseYoudaoKeepsTheAskedWord(t *testing.T) {
	data := map[string]any{
		"input":  "blast",
		"simple": map[string]any{"word": []any{map[string]any{"usphone": "blæst", "ukphone": "blɑːst"}}},
		"collins": map[string]any{"collins_entries": []any{
			map[string]any{"entries": map[string]any{"entry": []any{
				map[string]any{"tran_entry": []any{map[string]any{
					"pos_entry":  map[string]any{"pos": "N-COUNT"},
					"tran":       "A <b>blast</b> is a big explosion.",
					"exam_sents": map[string]any{"sent": []any{map[string]any{"eng_sent": "250 people were killed in the blast.", "chn_sent": "250人在大爆炸中丧生。"}}},
				}}},
			}}},
		}},
	}
	result, ok := parseYoudao("blast", data)
	if !ok {
		t.Fatal("matching entry rejected")
	}
	if result.Phonetic != "US /blæst/  UK /blɑːst/" {
		t.Errorf("phonetic = %q", result.Phonetic)
	}
	if len(result.Meanings) != 1 || result.Meanings[0].Pos != "N-COUNT" {
		t.Fatalf("meanings = %+v", result.Meanings)
	}
	if len(result.Meanings[0].Senses) != 1 || len(result.Meanings[0].Senses[0].Examples) != 1 {
		t.Fatalf("senses = %+v", result.Meanings[0].Senses)
	}
}

// TestLiveWordLookupIsStable is the bug that made a word look different on
// every click: Youdao's endpoint answered with a word at random. TR_LIVE=1
// runs it, since it reaches the network.
func TestLiveWordLookupIsStable(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1 to reach Youdao")
	}
	cfg := config.Load()
	client, _ := newChatClient(cfg)
	for _, word := range []string{"blast", "vein"} {
		var first wordResult
		for i := 0; i < 3; i++ {
			result := lookupWord(context.Background(), cfg, client, word)
			if result.Error != "" {
				t.Fatalf("%s: %s", word, result.Error)
			}
			if i == 0 {
				first = result
				continue
			}
			if result.Source != first.Source || result.Phonetic != first.Phonetic || len(result.Meanings) != len(first.Meanings) {
				t.Fatalf("%s changed between clicks: %+v then %+v", word, first, result)
			}
		}
		t.Logf("%s: %s %q %d meanings", word, first.Source, first.Phonetic, len(first.Meanings))
	}
}

// TestLiveAILookup asks the model for a word; TR_LIVE=1 runs it, since it
// reaches the provider.
func TestLiveAILookup(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1 to reach the provider")
	}
	cfg := config.Load()
	client, _ := newChatClient(cfg)
	result := aiLookup(context.Background(), cfg, client, "blast")
	if result.Error != "" {
		t.Fatalf("lookup failed: %s", result.Error)
	}
	if len(result.Meanings) == 0 || len(result.Meanings[0].Senses) == 0 {
		t.Fatalf("no meanings: %+v", result)
	}
	t.Logf("%s: %d meanings", result.Word, len(result.Meanings))
	for _, m := range result.Meanings {
		t.Logf("  %s %s — %s", m.Pos, m.ZH, m.Senses[0].Definition)
	}
}

// TestPlainTextKeepsRegisterNotes checks that only the HTML Youdao wraps words
// in is dropped: "<正式>" is a register note, not a tag.
func TestPlainTextKeepsRegisterNotes(t *testing.T) {
	got := plainText("<b>presence</b> 出席，<正式>（某人的）所在地方")
	want := "presence 出席，<正式>（某人的）所在地方"
	if got != want {
		t.Fatalf("plainText = %q, want %q", got, want)
	}
}
