package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"transreader-go/internal/config"
)

// TestLiveStreamTiming prints when each event of a streamed translation
// arrives, to tell a slow first token from a model that answers at the end.
func TestLiveStreamTiming(t *testing.T) {
	if os.Getenv("TR_LIVE") != "1" {
		t.Skip("set TR_LIVE=1 to call the provider")
	}
	cfg := config.Load()
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("provider=%s model=%s display=%s", cfg.ProviderName(), cfg.Model(), cfg.DisplayMode)

	var raw int
	start := time.Now()
	var firstPartial, firstComplete time.Duration
	err = func() error {
		// Count raw deltas with a direct call, then translate once.
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		return translateStream(ctx, cfg, client, "Attention mechanisms have become essential for most NLP tasks.",
			func(u StreamUpdate) {
				el := time.Since(start)
				if u.HasEN && firstPartial == 0 && u.EN != "" {
					firstPartial = el
					t.Logf("first en stream at %v: %q", el.Round(time.Millisecond), truncate(u.EN, 40))
				}
				if u.Final != nil {
					firstComplete = el
					t.Logf("complete at %v: %d chunks", el.Round(time.Millisecond), len(u.Final.Analysis.Chunks))
				}
			})
	}()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("first partial %v, complete %v, raw deltas %d", firstPartial.Round(time.Millisecond), firstComplete.Round(time.Millisecond), raw)

	// Probe the endpoint directly to see whether deltas carry reasoning.
	cmd := exec.Command("curl", "-s", "-N", "-m", "40",
		"-X", "POST", "https://api.deepseek.com/v1/chat/completions",
		"-H", "Content-Type: application/json",
		"-H", "Authorization: Bearer "+cfg.APIKey(),
		"-d", `{"model":"`+cfg.Model()+`","stream":true,"messages":[{"role":"user","content":"Say hi."}]}`)
	out, _ := cmd.Output()
	lines := strings.Split(string(out), "\n")
	felds := 0
	for _, line := range lines[:min(6, len(lines))] {
		if strings.TrimSpace(line) != "" {
			t.Logf("raw: %s", truncate(line, 160))
			felds++
		}
	}
}
