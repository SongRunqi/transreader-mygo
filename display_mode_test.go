package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
)

// TestOldDisplayModesBecomeAnalyze checks that a config from before the two
// modes opens in 分析: the old reading mode is what 分析 shows, and the old
// tree-first mode is gone.
func TestOldDisplayModesBecomeAnalyze(t *testing.T) {
	for _, tc := range []struct{ stored, want string }{
		{"read", config.DisplayAnalyze},
		{"analyze", config.DisplayAnalyze},
		{"", config.DisplayAnalyze},
		{"something", config.DisplayAnalyze},
		{"translate", config.DisplayTranslate},
		{" Translate ", config.DisplayTranslate},
	} {
		if got := config.NormalizeDisplayMode(tc.stored); got != tc.want {
			t.Errorf("NormalizeDisplayMode(%q) = %q, want %q", tc.stored, got, tc.want)
		}
	}

	dir := t.TempDir()
	t.Setenv("TR_CONFIG_DIR", dir)
	for stored, want := range map[string]string{"read": "analyze", "analyze": "analyze", "translate": "translate"} {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(`{"display_mode":"`+stored+`"}`), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := config.Load().DisplayMode; got != want {
			t.Errorf("stored %q loads as %q, want %q", stored, got, want)
		}
	}
	// A fresh install analyses, as it read before.
	_ = os.Remove(filepath.Join(dir, "config.json"))
	if got := config.Load().DisplayMode; got != config.DisplayAnalyze {
		t.Errorf("default display mode %q", got)
	}
}

// TestPromptForDisplayMode checks that 翻译 asks for the translation alone,
// 分析 for the reading prompt, and that a custom prompt wins over both.
func TestPromptForDisplayMode(t *testing.T) {
	cfg := &config.Config{DisplayMode: config.DisplayTranslate}
	if systemPromptFor(cfg) != promptTranslate {
		t.Error("翻译 does not use the translation prompt")
	}
	for _, field := range []string{"analysis", "structure", "tense", "tip"} {
		if strings.Contains(promptTranslate, `\"`+field+`\":`) {
			t.Errorf("the translation prompt still shows %q in its example", field)
		}
	}
	cfg.DisplayMode = config.DisplayAnalyze
	if systemPromptFor(cfg) != promptRead {
		t.Error("分析 does not use the reading prompt")
	}
	custom := "my prompt"
	cfg.SystemPrompt = &custom
	cfg.DisplayMode = config.DisplayTranslate
	if systemPromptFor(cfg) != custom {
		t.Error("a custom prompt is overridden")
	}
}

// TestTranslateOnlyStreamsSentences checks that the 翻译 answer, en and zh
// alone, streams and finishes as sentences with no grammar.
func TestTranslateOnlyStreamsSentences(t *testing.T) {
	answer := `[{"en":"Cats sleep.","zh":"猫睡觉。"},{"en":"Dogs run.","zh":"狗跑。"}]`
	p := &streamParser{sources: splitSourceSentences("Cats sleep. Dogs run.")}
	var finals []Sentence
	sawText := false
	for _, r := range answer {
		p.feed(string(r), func(u StreamUpdate) {
			if u.Final != nil {
				finals = append(finals, *u.Final)
			}
			if u.HasZH {
				sawText = true
			}
			if u.HasMeta || len(u.Chunks) > 0 || u.HasTip {
				t.Errorf("grammar in a translation-only answer: %+v", u)
			}
		})
	}
	if !sawText {
		t.Error("the Chinese did not stream before the sentence closed")
	}
	if len(finals) != 2 || finals[0].ZH != "猫睡觉。" || finals[1].EN != "Dogs run." || len(finals[0].Analysis.Chunks) != 0 {
		t.Fatalf("finals %+v", finals)
	}
}

// TestTranslateOnlyAsksTheModelForNoGrammar checks both engines in 翻译:
// the model gets the translation prompt, and DeepL's translation is all
// there is, with no call to the model.
func TestTranslateOnlyAsksTheModelForNoGrammar(t *testing.T) {
	var calls atomic.Int32
	var system string
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		system = req.Messages[0].Content
		b, _ := json.Marshal(`[{"en":"Cats sleep.","zh":"猫睡觉。"}]`)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	})
	cfg.DisplayMode = config.DisplayTranslate
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	sentences, err := translateText(context.Background(), cfg, client, "Cats sleep.")
	if err != nil || len(sentences) != 1 || sentences[0].ZH != "猫睡觉。" {
		t.Fatalf("AI engine: %v %+v", err, sentences)
	}
	if system != promptTranslate {
		t.Error("the model was not asked with the translation prompt")
	}

	newFakeDeepL(t, map[string]int64{"a:fx": 1000})
	calls.Store(0)
	cfg.TranslateOnlyEngine = config.EngineDeepL
	cfg.DeepLKeys = []string{"a:fx"}
	var revised bool
	err = translate(context.Background(), cfg, client, "Cats sleep. Dogs run.", func(u StreamUpdate) {
		if u.Revise {
			revised = true
		}
	})
	if err != nil {
		t.Fatalf("DeepL engine: %v", err)
	}
	if calls.Load() != 0 || revised {
		t.Errorf("DeepL in 翻译 asked the model for grammar: %d calls, revised %v", calls.Load(), revised)
	}
}

// TestTranslateOnlyHidesGrammar checks the windows in 翻译: a sentence that
// carries grammar, as one from the history may, shows only its English and
// Chinese, in the main window and in the result card.
func TestTranslateOnlyHidesGrammar(t *testing.T) {
	a := newTestApp()
	a.cfg.DisplayMode = config.DisplayTranslate
	a.items = []*item{{
		ID: 1, Text: "The study shows.", Source: "paste", Status: "done",
		cards: []*cardPart{{done: true, s: Sentence{
			EN: "The study shows.", ZH: "研究表明。",
			Structure: "主谓宾", Tense: "一般现在时", Tip: "that 引导宾语从句。",
			Analysis: struct {
				Chunks []Chunk `json:"chunks"`
			}{Chunks: []Chunk{{Role: "主语", EN: "The study", ZH: "该研究"}}},
		}}},
	}}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("研究表明。") || !tt.HasText("study") {
		t.Errorf("the translation is missing: %q", tt.Texts())
	}
	for _, hidden := range []string{"主谓宾", "一般现在时", "that 引导宾语从句。", "主语"} {
		if tt.HasText(hidden) {
			t.Errorf("%q shows in 翻译", hidden)
		}
	}

	b := textCardApp(t)
	b.cfg.DisplayMode = config.DisplayTranslate
	tc := ui.NewTester(b.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	if !tc.HasText("目标不是赢，而是学习。") {
		t.Errorf("the card's translation is missing: %q", tc.Texts())
	}
	if tc.HasText("语法结构") || tc.HasText("主系表") {
		t.Errorf("the card shows grammar in 翻译: %q", tc.Texts())
	}
}

// TestSettingsDisplayModes checks the 显示 page: the two modes, what each
// writes to the config, and the tree switch only where there is a tree.
func TestSettingsDisplayModes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings
	a.settingsForm.Section = "display"
	if a.settingsForm.DisplayMode != 1 {
		t.Fatalf("分析 is not selected for an analyze config: %d", a.settingsForm.DisplayMode)
	}
	tt := ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"翻译 + 解析", "仅翻译", "谁来翻译", "全部 AI", "AI + 翻译引擎", "语法树默认展开"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	for _, gone := range []string{"阅读模式", "分析模式", "分析"} {
		if tt.HasText(gone) {
			t.Errorf("the old mode %q still shows", gone)
		}
	}

	a.settingsForm.DisplayMode = 0
	a.commitSettings()
	if cfg := config.Load(); cfg.DisplayMode != config.DisplayTranslate {
		t.Fatalf("翻译 saved as %q", cfg.DisplayMode)
	}
	tt = ui.NewTester(a.view, 900, 700)
	if tt.HasText("语法树默认展开") {
		t.Error("the tree switch shows in 翻译")
	}

	a.settingsForm.DisplayMode = 1
	a.commitSettings()
	if cfg := config.Load(); cfg.DisplayMode != config.DisplayAnalyze {
		t.Fatalf("分析 saved as %q", cfg.DisplayMode)
	}
}

// TestCLITranslateModes checks --mode: analyze by default whatever the app
// displays, translate on request, the old read still taken, anything else
// refused.
func TestCLITranslateModes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	var system atomic.Value
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		system.Store(req.Messages[0].Content)
		answer := `[{"en":"Cats sleep.","zh":"猫睡觉。","structure":"主谓","tense":"一般现在时","analysis":{"chunks":[{"role":"主语","en":"Cats","zh":"猫"}]},"tip":"t"}]`
		if req.Messages[0].Content == promptTranslate {
			answer = `[{"en":"Cats sleep.","zh":"猫睡觉。"}]`
		}
		b, _ := json.Marshal(answer)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	})
	full := config.Load()
	full.Provider, full.APIKeys = cfg.Provider, cfg.APIKeys
	full.DisplayMode = config.DisplayTranslate // the app shows translations only
	if err := full.Save(); err != nil {
		t.Fatal(err)
	}

	type out struct {
		Mode      string           `json:"mode"`
		Sentences []map[string]any `json:"sentences"`
	}
	run := func(args ...string) out {
		t.Helper()
		env, code := runCommand(t, cmdTranslate, append([]string{"--no-save"}, args...)...)
		if !env.OK {
			t.Fatalf("%v: code %d err %+v", args, code, env.Error)
		}
		var o out
		if err := json.Unmarshal(env.Data, &o); err != nil {
			t.Fatal(err)
		}
		return o
	}

	o := run("Cats sleep.")
	if o.Mode != "analyze" || system.Load() != promptRead || o.Sentences[0]["analysis"] == nil {
		t.Errorf("default: mode %q analysis %v", o.Mode, o.Sentences[0]["analysis"])
	}
	o = run("--mode", "read", "Cats sleep.")
	if o.Mode != "analyze" || system.Load() != promptRead {
		t.Errorf("read: mode %q", o.Mode)
	}
	o = run("--mode", "translate", "Cats sleep.")
	if o.Mode != "translate" || system.Load() != promptTranslate || o.Sentences[0]["zh"] != "猫睡觉。" {
		t.Errorf("translate: mode %q sentences %v", o.Mode, o.Sentences)
	}
	if _, ok := o.Sentences[0]["analysis"]; ok {
		t.Errorf("translate kept an analysis block: %v", o.Sentences[0])
	}

	env, _ := runCommand(t, cmdTranslate, "--mode", "tree", "Cats sleep.")
	if env.OK || env.Error == nil || env.Error.Code != "usage" {
		t.Errorf("--mode tree: %+v", env.Error)
	}
}

// TestShownTenseHidesNone checks a sentence with no tense gets no tense
// pill, as the structure pill already names it a phrase or an imperative.
func TestShownTenseHidesNone(t *testing.T) {
	for in, want := range map[string]string{
		"无（非完整句）":      "",
		"无（祈使句）":       "",
		"无":            "",
		"一般现在时":        "一般现在时",
		"一般现在时 / 被动语态": "一般现在时 / 被动语态",
	} {
		if got := shownTense(in); got != want {
			t.Errorf("shownTense(%q) = %q, want %q", in, got, want)
		}
	}
}
