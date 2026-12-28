package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
)

// TestRunWithDeepL runs a translation in the window with DeepL: the
// sentences come from DeepL, the grammar from the model, and the toolbar
// shows what the key has left.
func TestRunWithDeepL(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	f := newFakeDeepL(t, map[string]int64{"a:fx": 500000})
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		answer := `[{"en":"Cats sleep.","structure":"主谓","tense":"一般现在时","analysis":{"chunks":[{"role":"主语","en":"Cats","zh":"猫"},{"role":"谓语","en":"sleep.","zh":"睡觉"}]},"tip":"简单句"}]`
		b, _ := json.Marshal(answer)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	})
	a := newTestApp()
	a.cfg.Provider, a.cfg.APIKeys = cfg.Provider, cfg.APIKeys
	a.cfg.Engine, a.cfg.DeepLKeys = config.EngineDeepL, []string{"a:fx"}
	client, _ := newChatClient(a.cfg)
	a.client = client
	f.used["a:fx"] = 120000

	it := &item{ID: 1, Kind: kindTranslation, Text: "Cats sleep.", Source: "paste", Started: time.Now(), Status: "loading"}
	a.items = []*item{it}
	a.run(it)

	if it.Status != "done" || len(it.cards) != 1 || len(it.Sentences) != 1 {
		t.Fatalf("status %q, %d cards, %d sentences, err %q", it.Status, len(it.cards), len(it.Sentences), it.Err)
	}
	s := it.Sentences[0]
	if s.ZH != "译：Cats sleep." || s.Tip != "简单句" || len(it.cards[0].s.Analysis.Chunks) != 2 {
		t.Fatalf("sentence %+v", s)
	}
	// The usage is read in the background after the translation.
	deadline := time.Now().Add(2 * time.Second)
	for !deeplKeys.views(a.cfg.DeepLKeys)[0].Known && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	tt := ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"译：Cats sleep.", "简单句", "DeepL 剩余 38 万字符"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

// TestRunWithDeepLNotesAFailedAnalysis checks that the translation stands
// when the model fails, with a line saying the analysis is missing.
func TestRunWithDeepLNotesAFailedAnalysis(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	newFakeDeepL(t, map[string]int64{"a:fx": 500000})
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	})
	a := newTestApp()
	a.cfg.Provider, a.cfg.APIKeys = cfg.Provider, cfg.APIKeys
	a.cfg.Engine, a.cfg.DeepLKeys = config.EngineDeepL, []string{"a:fx"}
	a.client, _ = newChatClient(a.cfg)
	it := &item{ID: 1, Kind: kindTranslation, Text: "Cats sleep.", Source: "paste", Started: time.Now(), Status: "loading"}
	a.items = []*item{it}
	a.run(it)
	if it.Status != "done" || !strings.Contains(it.Note, "语法分析没有完成") || it.Sentences[0].ZH != "译：Cats sleep." {
		t.Fatalf("status %q note %q sentences %+v", it.Status, it.Note, it.Sentences)
	}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText(it.Note) {
		t.Errorf("note not shown: %q", tt.Texts())
	}
}

// TestSettingsEngineAndFormat sets the engine, the DeepL keys, the API
// format and the address on the settings page, and reads them back.
func TestSettingsEngineAndFormat(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	newFakeDeepL(t, map[string]int64{})
	a := newTestApp()
	a.cfg.Provider = "glm"
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings
	a.settingsForm.Section = "engine"
	a.settingsForm.AnalyzeBy = 1
	a.settingsForm.Machine = 2 // DeepL
	a.settingsForm.DeepLKeys = []string{" key-one:fx ", "key-two", "key-two"}
	a.settingsForm.Format = 1
	a.commitSettings()

	cfg := config.Load()
	if !cfg.UseDeepL() || strings.Join(cfg.DeepLKeys, ",") != "key-one:fx,key-two" {
		t.Fatalf("engine %q keys %q", cfg.Engine, cfg.DeepLKeys)
	}
	if cfg.APIFormat() != config.FormatAnthropic || cfg.BaseURL() != "https://open.bigmodel.cn/api/anthropic" {
		t.Fatalf("format %q base %q", cfg.APIFormat(), cfg.BaseURL())
	}
	a.settingsForm = a.formFromConfig()
	a.settingsForm.Section = "engine"
	tt := ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"翻译引擎", "DeepL API Key", "••••-one", "Free", "Pro"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}

	// Back to OpenAI format with an address of the reader's own.
	a.settingsForm.Section = "provider"
	a.settingsForm.Format = 0
	a.settingsForm.BaseURL = " https://proxy.example.com/v1 "
	a.commitSettings()
	cfg = config.Load()
	if cfg.APIFormat() != config.FormatOpenAI || cfg.BaseURL() != "https://proxy.example.com/v1" || len(cfg.APIFormats) != 0 {
		t.Fatalf("format %q base %q formats %v", cfg.APIFormat(), cfg.BaseURL(), cfg.APIFormats)
	}
	tt = ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"接口格式", "接口地址", "OpenAI 兼容", "Anthropic"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}
