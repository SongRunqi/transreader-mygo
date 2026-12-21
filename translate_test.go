package main

import (
	"context"
	"os"
	"strings"
	"testing"

	"transreader-go/internal/config"
)

func TestExtractObjectsPartial(t *testing.T) {
	// A sentence streaming in: nothing complete until the object closes.
	buf := `[{"en": "Hello.", "zh": "你好。", "structure": "主谓`
	objs, rest := extractObjects(buf)
	if len(objs) != 0 {
		t.Fatalf("got %d complete objects, want 0", len(objs))
	}
	if !strings.Contains(rest, `"structure": "主谓`) {
		t.Fatalf("rest = %q, want the incomplete object kept", rest)
	}
	map1, map2, ok := partialENZH(buf)
	if !ok || map1 != "Hello." || map2 != "你好。" {
		t.Fatalf("partialENZH = (%q, %q, %v)", map1, map2, ok)
	}

	// Closing the object completes it, and the rest is what follows.
	buf += `", "tense": "一般现在时"}]`
	objs, rest = extractObjects(buf)
	if len(objs) != 1 {
		t.Fatalf("got %d complete objects, want 1", len(objs))
	}
	if strings.TrimSpace(rest) != "" {
		t.Fatalf("rest = %q, want empty", rest)
	}
}

func TestExtractObjectsTwoSentences(t *testing.T) {
	buf := `[{"en":"A.","zh":"甲。"},{"en":"B.","zh":"乙。"}]`
	objs, _ := extractObjects(buf)
	if len(objs) != 2 {
		t.Fatalf("got %d objects, want 2", len(objs))
	}
	if !strings.Contains(string(objs[1]), `"B."`) {
		t.Fatalf("second object = %s", objs[1])
	}
}

func TestExtractObjectsIgnoresCodeFence(t *testing.T) {
	buf := "```json\n[{\"en\":\"A.\",\"zh\":\"甲。\"}]"
	objs, _ := extractObjects(buf)
	if len(objs) != 1 {
		t.Fatalf("got %d objects, want 1", len(objs))
	}
}

func TestPartialENZHNeedsBothFields(t *testing.T) {
	if _, _, ok := partialENZH(`[{"en": "Hello.`); ok {
		t.Fatal("partialENZH matched without zh")
	}
}

func TestSentenceUnmarshal(t *testing.T) {
	raw := `{"en":"The study shows.","zh":"研究表明。","structure":"主谓宾","tense":"一般现在时",
	"analysis":{"chunks":[{"role":"主语","en":"The study","zh":"该研究"},
	{"role":"宾语从句","children":[{"role":"引导词","en":"that","zh":"（引导词）"}]}]},
	"tip":"that 引导宾语从句。"}`
	var s Sentence
	if err := unmarshalSentence(raw, &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Analysis.Chunks) != 2 || len(s.Analysis.Chunks[1].Children) != 1 {
		t.Fatalf("tree = %+v", s.Analysis.Chunks)
	}
	if s.Analysis.Chunks[1].Children[0].Role != "引导词" {
		t.Fatalf("child role = %q", s.Analysis.Chunks[1].Children[0].Role)
	}
}

// TestLiveTranslation calls the configured provider; it runs only with
// TR_LIVE=1, since it spends the user's API quota.
func TestLiveTranslation(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1 to call the provider")
	}
	cfg := config.Load()
	if cfg.APIKey() == "" {
		t.Fatal("no API key configured")
	}
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var complete, partial int
	var last Sentence
	err = translateStream(context.Background(), cfg, client,
		"Attention mechanisms have become essential for most NLP tasks.", func(u StreamUpdate) {
			if u.Final != nil {
				complete++
				last = *u.Final
			} else {
				partial++
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if complete == 0 {
		t.Fatal("no complete sentence arrived")
	}
	t.Logf("complete=%d partial=%d en=%q zh=%q chunks=%d", complete, partial, last.EN, last.ZH, len(last.Analysis.Chunks))
	if last.EN == "" || last.ZH == "" {
		t.Fatal("sentence without en/zh")
	}
}
