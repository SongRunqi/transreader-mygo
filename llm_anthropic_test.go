package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"transreader-go/internal/config"
)

// TestStreamAnthropic checks the Messages API request and the reading of
// its event stream: text deltas only, thinking skipped.
func TestStreamAnthropic(t *testing.T) {
	var got anthropicRequest
	var header http.Header
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header, path = r.Header.Clone(), r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\"}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"thinking_delta\",\"thinking\":\"hmm\"}}\n\n"+
			"event: ping\ndata: {\"type\":\"ping\"}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"你\"}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":1,\"delta\":{\"type\":\"text_delta\",\"text\":\"好\"}}\n\n"+
			"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"end_turn\"}}\n\n"+
			"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n")
	}))
	defer srv.Close()
	config.Providers["test-anthropic"] = config.Provider{Name: "Test", BaseURL: srv.URL + "/v1", AnthropicURL: srv.URL + "/anthropic", Model: "m", Format: config.FormatAnthropic}
	defer delete(config.Providers, "test-anthropic")
	cfg := &config.Config{Provider: "test-anthropic", APIKeys: map[string]string{"test-anthropic": "k"}}
	client, _ := newChatClient(cfg)
	var out string
	if err := client.stream(context.Background(), cfg, "sys", "hi", 0, func(d string) { out += d }); err != nil {
		t.Fatal(err)
	}
	if out != "你好" {
		t.Errorf("got %q", out)
	}
	if path != "/anthropic/v1/messages" {
		t.Errorf("path %q", path)
	}
	if header.Get("x-api-key") != "k" || header.Get("Authorization") != "Bearer k" || header.Get("anthropic-version") != anthropicVersion {
		t.Errorf("headers %v", header)
	}
	if got.System != "sys" || got.Model != "m" || len(got.Messages) != 1 || got.Messages[0].Role != "user" || !got.Stream || got.MaxTokens != 8192 {
		t.Errorf("request %+v", got)
	}
	if got.Thinking == nil || got.Thinking.Type != "disabled" || got.Output != nil {
		t.Errorf("a compatible API should get thinking disabled: %+v", got)
	}

	// The same provider in OpenAI format goes to chat completions.
	cfg.APIFormats = map[string]string{"test-anthropic": config.FormatOpenAI}
	if cfg.BaseURL() != srv.URL+"/v1" {
		t.Errorf("openai base %q", cfg.BaseURL())
	}
}

func TestStreamAnthropicError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "event: error\ndata: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n\n")
	}))
	defer srv.Close()
	cfg := &config.Config{Provider: "custom", APIKeys: map[string]string{"custom": "k"}, CustomModels: map[string]string{"custom": "m"},
		APIFormats: map[string]string{"custom": config.FormatAnthropic}, BaseURLs: map[string]string{"custom": srv.URL}}
	client, _ := newChatClient(cfg)
	err := client.stream(context.Background(), cfg, "s", "u", 0, func(string) {})
	if err == nil || err.Error() != "Overloaded" {
		t.Fatalf("got %v", err)
	}
}

func TestAnthropicBodyForClaude(t *testing.T) {
	cfg := &config.Config{Provider: "anthropic", APIKeys: map[string]string{}, CustomModels: map[string]string{}}
	b := anthropicBody(cfg, "s", "u")
	if b.Model != "claude-opus-5-5" || b.MaxTokens != 32000 || b.Thinking != nil || b.Output == nil || b.Output.Effort != "low" {
		t.Errorf("body %+v", b)
	}
	cfg.CustomModels["anthropic"] = "claude-haiku-4-5"
	if b := anthropicBody(cfg, "s", "u"); b.Output != nil {
		t.Errorf("Haiku 4.5 takes no effort: %+v", b)
	}
}

func TestEndpoints(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.anthropic.com":          "https://api.anthropic.com/v1/messages",
		"https://api.deepseek.com/anthropic": "https://api.deepseek.com/anthropic/v1/messages",
		"https://x.com/v1/":                  "https://x.com/v1/messages",
		"https://x.com/v1/messages":          "https://x.com/v1/messages",
	} {
		if got := anthropicEndpoint(in); got != want {
			t.Errorf("anthropicEndpoint(%q) = %q", in, got)
		}
	}
	if openAIEndpoint("https://x.com/v1/") != "https://x.com/v1/chat/completions" || openAIEndpoint("https://x.com/v1/chat/completions") != "https://x.com/v1/chat/completions" {
		t.Error("openAIEndpoint")
	}
}

func TestClaudeTakesEffort(t *testing.T) {
	for model, want := range map[string]bool{
		"claude-opus-5-5": true, "claude-haiku-5-5": true, "claude-sonnet-5": true, "claude-fable-5-2": true,
		"claude-opus-4-6": true, "claude-sonnet-4-6": true, "claude-sonnet-4-5": false, "claude-haiku-4-5": false,
		"deepseek-chat": false,
	} {
		if got := claudeTakesEffort(model); got != want {
			t.Errorf("claudeTakesEffort(%q) = %v", model, got)
		}
	}
}
