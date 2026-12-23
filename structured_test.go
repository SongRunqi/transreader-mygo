package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"transreader-go/internal/config"
)

// TestParserTakesTheSentencesWrapper feeds the object a provider held to
// JSON writes, a few characters at a time, and checks the sentences come
// out as they do from a bare array, with the uncertain field kept.
func TestParserTakesTheSentencesWrapper(t *testing.T) {
	answer := "```json\n" + `{"sentences": [{"en":"Let's go.","zh":"走吧。","structure":"祈使句","tense":"无（祈使句）","analysis":{"chunks":[{"role":"谓语","en":"Let","zh":"让"}]},"tip":"t","uncertain":"go 的作用"},{"en":"Done.","zh":"完成。"}]}` + "\n```"
	for _, step := range []int{1, 3, 7, len(answer)} {
		p := &streamParser{}
		var finals []Sentence
		for i := 0; i < len(answer); i += step {
			end := min(i+step, len(answer))
			p.feed(answer[i:end], func(u StreamUpdate) {
				if u.Final != nil {
					finals = append(finals, *u.Final)
				}
			})
		}
		if len(finals) != 2 || finals[0].EN != "Let's go." || finals[0].Uncertain != "go 的作用" || finals[1].ZH != "完成。" {
			t.Errorf("step %d: %+v", step, finals)
		}
	}
}

// TestParserStillTakesAnArray keeps a custom prompt's bare array working.
func TestParserStillTakesAnArray(t *testing.T) {
	p := &streamParser{}
	var n int
	p.feed(`[{"en":"A.","zh":"甲。"},{"en":"B.","zh":"乙。"}]`, func(u StreamUpdate) {
		if u.Final != nil {
			n++
		}
	})
	if n != 2 {
		t.Errorf("%d sentences, want 2", n)
	}
}

// structuredProvider is a fake OpenAI-format provider under a built-in id,
// so the JSON-object rule applies to it.
func structuredProvider(t *testing.T, id string, handler http.HandlerFunc) *config.Config {
	t.Helper()
	cfg := retryProvider(t, handler)
	info := config.Providers["test-retry"]
	old, had := config.Providers[id]
	config.Providers[id] = info
	t.Cleanup(func() {
		if had {
			config.Providers[id] = old
		} else {
			delete(config.Providers, id)
		}
	})
	cfg.Provider = id
	cfg.APIKeys = map[string]string{id: "k"}
	jsonObjectRefused.Delete(openAIEndpoint(info.BaseURL))
	return cfg
}

func sseAnswer(w http.ResponseWriter, answer string) {
	b, _ := json.Marshal(answer)
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
}

// TestAnalysisAsksForAJSONObject checks the request the analysis sends a
// provider that takes response_format, and that the source goes in tags.
func TestAnalysisAsksForAJSONObject(t *testing.T) {
	var got chatRequest
	cfg := structuredProvider(t, "deepseek", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		sseAnswer(w, `{"sentences":[{"en":"Cats sleep.","zh":"猫睡觉。"}]}`)
	})
	client, _ := newChatClient(cfg)
	var finals int
	if err := translate(context.Background(), cfg, client, "Cats sleep.", func(u StreamUpdate) {
		if u.Final != nil {
			finals++
		}
	}); err != nil {
		t.Fatal(err)
	}
	if got.ResponseFormat == nil || got.ResponseFormat.Type != "json_object" {
		t.Errorf("response_format = %+v", got.ResponseFormat)
	}
	if got.Messages[1].Content != "<source>\nCats sleep.\n</source>" {
		t.Errorf("user message %q", got.Messages[1].Content)
	}
	if finals != 1 {
		t.Errorf("%d sentences", finals)
	}
}

// TestJSONObjectRefusedFallsBack asks again without response_format when the
// provider answers it with 400, and does not ask with it there again.
func TestJSONObjectRefusedFallsBack(t *testing.T) {
	var calls, withFormat atomic.Int32
	cfg := structuredProvider(t, "kimi", func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.ResponseFormat != nil {
			withFormat.Add(1)
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"error":{"message":"response_format is not supported"}}`)
			return
		}
		sseAnswer(w, `[{"en":"Cats sleep.","zh":"猫睡觉。"}]`)
	})
	client, _ := newChatClient(cfg)
	for range 2 {
		if err := translate(context.Background(), cfg, client, "Cats sleep.", func(StreamUpdate) {}); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 3 || withFormat.Load() != 1 {
		t.Errorf("calls %d, with format %d; want 3 and 1", calls.Load(), withFormat.Load())
	}
}

// TestOtherCallsStayPlain leaves response_format off a provider that is not
// known to take it, and off calls that are not the translation.
func TestOtherCallsStayPlain(t *testing.T) {
	var got chatRequest
	cfg := structuredProvider(t, "minimax", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		sseAnswer(w, `[{"en":"A.","zh":"甲。"}]`)
	})
	client, _ := newChatClient(cfg)
	if err := translate(context.Background(), cfg, client, "A.", func(StreamUpdate) {}); err != nil {
		t.Fatal(err)
	}
	if got.ResponseFormat != nil {
		t.Errorf("minimax was asked for %+v", got.ResponseFormat)
	}
	cfg2 := structuredProvider(t, "glm", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		sseAnswer(w, "ok")
	})
	client2, _ := newChatClient(cfg2)
	got = chatRequest{}
	if err := client2.stream(context.Background(), cfg2, "s", "u", 0, func(string) {}); err != nil {
		t.Fatal(err)
	}
	if got.ResponseFormat != nil || strings.Contains(got.Messages[1].Content, "<source>") {
		t.Errorf("a plain call was changed: %+v", got)
	}
}
