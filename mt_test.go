package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"transreader-go/internal/config"

	"github.com/egoist/mygo/ui"
)

// fakeGoogle answers like Google's widget: the text's lines, each with 译
// in front, as segments. lose drops the last line, as a reply that merged two.
func fakeGoogle(t *testing.T, lose *atomic.Bool, calls *atomic.Int32) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("client") != "gtx" || r.URL.Query().Get("tl") != "zh-CN" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		q := r.URL.Query().Get("q")
		if q == "robot" {
			fmt.Fprint(w, "<html>sorry</html>")
			return
		}
		lines := strings.Split(q, "\n")
		if lose != nil && lose.Load() && len(lines) > 1 {
			lines = lines[:len(lines)-1]
		}
		var segs []any
		for i, l := range lines {
			zh := "译" + l
			if i < len(lines)-1 {
				zh += "\n"
			}
			segs = append(segs, []any{zh, l, nil, nil, 10})
		}
		segs = append(segs, []any{nil, nil, "yì"})
		json.NewEncoder(w).Encode([]any{segs, nil, "en"})
	}))
	t.Cleanup(srv.Close)
	old := googleTranslateURL
	googleTranslateURL = srv.URL
	t.Cleanup(func() { googleTranslateURL = old })
}

func TestGoogleTranslatesSentenceBySentence(t *testing.T) {
	var lose atomic.Bool
	var calls atomic.Int32
	fakeGoogle(t, &lose, &calls)
	c := testClient(t)
	got, err := c.googleTranslate(context.Background(), []string{"Cats sleep.", "Dogs run."})
	if err != nil || strings.Join(got, "|") != "译Cats sleep.|译Dogs run." || calls.Load() != 1 {
		t.Fatalf("got %q, %v, %d calls", got, err, calls.Load())
	}
	// Lines that do not match: each sentence is asked for alone.
	lose.Store(true)
	calls.Store(0)
	got, err = c.googleTranslate(context.Background(), []string{"A.", "B.", "C."})
	if err != nil || strings.Join(got, "|") != "译A.|译B.|译C." || calls.Load() != 4 {
		t.Fatalf("fallback got %q, %v, %d calls", got, err, calls.Load())
	}
	if _, err := c.googleTranslate(context.Background(), []string{"robot"}); err == nil || !strings.Contains(err.Error(), "限制") {
		t.Fatalf("a robot page reads as %v", err)
	}
}

func TestBatchesKeepSentencesInOrder(t *testing.T) {
	src := []string{"aaaa", "bbbb", "cccc", "dddddddddd", "e"}
	got := batches(src, 2, 9)
	want := [][2]int{{0, 2}, {2, 3}, {3, 4}, {4, 5}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("batches %v, want %v", got, want)
	}
}

// fakeBing is Edge's translator: a token, and translations that need it.
type fakeBing struct {
	tokens atomic.Int32
	expire atomic.Bool // turn the first token down, as one that ran out
}

func newFakeBing(t *testing.T) *fakeBing {
	t.Helper()
	f := &fakeBing{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/auth":
			n := f.tokens.Add(1)
			fmt.Fprintf(w, "token%d", n)
		case "/translate":
			tok := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !strings.HasPrefix(tok, "token") || (f.expire.Load() && tok == "token1") {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":{"code":401000,"message":"expired"}}`)
				return
			}
			if r.URL.Query().Get("to") != "zh-Hans" {
				http.Error(w, "to", http.StatusBadRequest)
				return
			}
			var in []struct{ Text string }
			json.NewDecoder(r.Body).Decode(&in)
			var out []any
			for _, it := range in {
				out = append(out, map[string]any{"translations": []any{map[string]string{"text": "必" + it.Text, "to": "zh-Hans"}}})
			}
			json.NewEncoder(w).Encode(out)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	oldA, oldT := bingAuthURL, bingTranslateURL
	bingAuthURL, bingTranslateURL = srv.URL+"/auth", srv.URL+"/translate"
	bingToken.mu.Lock()
	bingToken.val = ""
	bingToken.mu.Unlock()
	t.Cleanup(func() {
		bingAuthURL, bingTranslateURL = oldA, oldT
		bingToken.mu.Lock()
		bingToken.val = ""
		bingToken.mu.Unlock()
	})
	return f
}

func TestBingTranslatesAndRenewsItsToken(t *testing.T) {
	f := newFakeBing(t)
	f.expire.Store(true)
	c := testClient(t)
	got, err := c.bingTranslate(context.Background(), []string{"Cats sleep.", "Dogs run."})
	if err != nil || strings.Join(got, "|") != "必Cats sleep.|必Dogs run." {
		t.Fatalf("got %q, %v", got, err)
	}
	if f.tokens.Load() != 2 {
		t.Fatalf("a turned-down token was not renewed: %d tokens", f.tokens.Load())
	}
	// The token is kept for the next translation.
	if _, err := c.bingTranslate(context.Background(), []string{"Again."}); err != nil || f.tokens.Load() != 2 {
		t.Fatalf("token not kept: %v, %d tokens", err, f.tokens.Load())
	}
}

// TestEnginesInBothModes checks that each mode uses its own choice: an engine
// alone in 仅翻译 asks no model, and 翻译 + 解析 with all AI never asks the
// engine.
func TestEnginesInBothModes(t *testing.T) {
	var calls atomic.Int32
	fakeGoogle(t, nil, &calls)
	var modelCalls atomic.Int32
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		modelCalls.Add(1)
		b, _ := json.Marshal(`{"sentences":[{"en":"Cats sleep.","zh":"猫睡觉。"}]}`)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	})
	cfg.Engine, cfg.TranslateOnlyEngine = config.EngineAI, config.EngineGoogle
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.DisplayMode = config.DisplayTranslate
	got, err := translateText(context.Background(), cfg, client, "Cats sleep. Dogs run.")
	if err != nil || len(got) != 2 || got[0].ZH != "译Cats sleep." || modelCalls.Load() != 0 {
		t.Fatalf("仅翻译 with 谷歌: %+v %v, %d model calls", got, err, modelCalls.Load())
	}
	calls.Store(0)
	cfg.DisplayMode = config.DisplayAnalyze
	got, err = translateText(context.Background(), cfg, client, "Cats sleep.")
	if err != nil || len(got) != 1 || got[0].ZH != "猫睡觉。" || calls.Load() != 0 || modelCalls.Load() != 1 {
		t.Fatalf("翻译 + 解析 with AI: %+v %v, %d engine calls", got, err, calls.Load())
	}
}

// TestOldEngineConfigsMapToBothModes checks a config from before 仅翻译 had
// its own engine: the one engine serves both modes, and is the one picked
// last.
func TestOldEngineConfigsMapToBothModes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TR_CONFIG_DIR", dir)
	write := func(s string) {
		if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"translate_engine":"deepl","deepl_api_keys":["k:fx"],"display_mode":"translate"}`)
	cfg := config.Load()
	if cfg.Engine != config.EngineDeepL || cfg.TranslateOnlyEngine != config.EngineDeepL || cfg.MachineEngine != config.EngineDeepL || !cfg.UseDeepL() {
		t.Fatalf("old deepl config: %+v", cfg)
	}
	write(`{"translate_engine":"ai","deepl_api_keys":["k:fx"]}`)
	cfg = config.Load()
	if cfg.Engine != config.EngineAI || cfg.TranslateOnlyEngine != config.EngineAI || cfg.MachineEngine != config.EngineDeepL {
		t.Fatalf("old ai config with a key: %+v", cfg)
	}
	write(`{"translate_engine":"nonsense"}`)
	cfg = config.Load()
	if cfg.Engine != config.EngineAI || cfg.MachineEngine != "" || cfg.TTS != config.TTSSystem || cfg.Voice() != config.DefaultBingVoice {
		t.Fatalf("unknown engine: %+v", cfg)
	}

	// The new keys come back as saved.
	cfg.Engine, cfg.TranslateOnlyEngine, cfg.MachineEngine = config.EngineBing, config.EngineAI, config.EngineBing
	cfg.TTS, cfg.TTSVoice, cfg.TTSRate = config.TTSBing, "en-GB-RyanNeural", 99
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	cfg = config.Load()
	if cfg.Engine != config.EngineBing || cfg.TranslateOnlyEngine != config.EngineAI || !cfg.BingTTS() || cfg.Voice() != "en-GB-RyanNeural" || cfg.TTSRate != 50 {
		t.Fatalf("saved: %+v", cfg)
	}
}

// TestSettingsTranslateOnlyEngine checks the 翻译模式 page in 仅翻译: picking
// the engine there leaves 翻译 + 解析 as it was.
func TestSettingsTranslateOnlyEngine(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings
	a.settingsForm.Section = "display"
	a.settingsForm.DisplayMode = 0
	a.settingsForm.TranslateBy = 0
	a.settingsForm.Machine = 1 // 必应
	a.commitSettings()
	cfg := config.Load()
	if cfg.TranslateOnlyEngine != config.EngineBing || cfg.Engine != config.EngineAI || cfg.ActiveEngine() != config.EngineBing {
		t.Fatalf("translate-only %q analyze %q", cfg.TranslateOnlyEngine, cfg.Engine)
	}
	tt := ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"仅翻译", "翻译引擎", "谷歌", "必应", "DeepL"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("语法树默认展开") {
		t.Error("the tree switch shows in 仅翻译")
	}

	a.settingsForm.Section = "tts"
	a.settingsForm.TTS = 1
	a.settingsForm.Voice = voiceLabel("en-GB-SoniaNeural")
	a.settingsForm.TTSSpeed = 2
	a.commitSettings()
	cfg = config.Load()
	if !cfg.BingTTS() || cfg.Voice() != "en-GB-SoniaNeural" || cfg.TTSRate != 20 {
		t.Fatalf("tts %q voice %q rate %d", cfg.TTS, cfg.Voice(), cfg.TTSRate)
	}
	tt = ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"朗读声音", "音色", "语速", "试听"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

// TestComposerSwitchNamesTheEngine checks the input's switch: it offers the
// engine picked last, and switching it changes only the mode in use.
func TestComposerSwitchNamesTheEngine(t *testing.T) {
	a := composerApp(t)
	a.cfg.MachineEngine = config.EngineGoogle
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("谷歌") {
		t.Fatalf("no 谷歌 switch in %q", tt.Texts())
	}
	a.setEngine(config.EngineGoogle)
	if a.cfg.Engine != config.EngineGoogle || a.cfg.TranslateOnlyEngine != config.EngineAI {
		t.Fatalf("engine %q translate-only %q", a.cfg.Engine, a.cfg.TranslateOnlyEngine)
	}
}
