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

// fakeGoogle answers like Google's endpoints: the single endpoint gives the
// text's lines, each with 译 in front, as segments; the t endpoint gives one
// [translation, language] per q. limited lists the endpoints that turn the
// network away, as Google's redirect to its "unusual traffic" page.
type fakeGoogle struct {
	calls   atomic.Int32
	lose    atomic.Bool // the single endpoint drops the last line
	limited map[string]bool
}

func newFakeGoogle(t *testing.T, limited ...string) *fakeGoogle {
	t.Helper()
	f := &fakeGoogle{limited: map[string]bool{}}
	for _, l := range limited {
		f.limited[l] = true
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/sorry/index", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		fmt.Fprint(w, "<html>unusual traffic</html>")
	})
	mux.HandleFunc("/translate_a/single", func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		client := r.URL.Query().Get("client")
		if f.limited[client] {
			http.Redirect(w, r, "/sorry/index", http.StatusFound)
			return
		}
		if r.URL.Query().Get("tl") != "zh-CN" || r.Header.Get("User-Agent") == "" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		lines := strings.Split(r.URL.Query().Get("q"), "\n")
		if f.lose.Load() && len(lines) > 1 {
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
	})
	mux.HandleFunc("/translate_a/t", func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if f.limited["dict-chrome-ex"] {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var out []any
		for _, q := range r.URL.Query()["q"] {
			out = append(out, []string{"译" + q, "en"})
		}
		json.NewEncoder(w).Encode(out)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := googleEndpoints
	googleEndpoints = []googleEndpoint{
		{"at", srv.URL + "/translate_a/single?client=at&dt=t", false},
		{"t", srv.URL + "/translate_a/t?client=dict-chrome-ex", true},
		{"gtx", srv.URL + "/translate_a/single?client=gtx&dt=t", false},
	}
	googleLast.mu.Lock()
	googleLast.idx = 0
	googleLast.mu.Unlock()
	t.Cleanup(func() {
		googleEndpoints = old
		googleLast.mu.Lock()
		googleLast.idx = 0
		googleLast.mu.Unlock()
	})
	return f
}

func TestGoogleTranslatesSentenceBySentence(t *testing.T) {
	f := newFakeGoogle(t)
	c := testClient(t)
	got, err := c.googleTranslate(context.Background(), []string{"Cats sleep.", "Dogs run."})
	if err != nil || strings.Join(got, "|") != "译Cats sleep.|译Dogs run." || f.calls.Load() != 1 {
		t.Fatalf("got %q, %v, %d calls", got, err, f.calls.Load())
	}
	// Lines that do not match: each sentence is asked for alone.
	f.lose.Store(true)
	f.calls.Store(0)
	got, err = c.googleTranslate(context.Background(), []string{"A.", "B.", "C."})
	if err != nil || strings.Join(got, "|") != "译A.|译B.|译C." || f.calls.Load() != 4 {
		t.Fatalf("fallback got %q, %v, %d calls", got, err, f.calls.Load())
	}
}

// TestGoogleMovesPastALimitedEndpoint checks that an endpoint turning the
// network away hands over to the next, which is then tried first.
func TestGoogleMovesPastALimitedEndpoint(t *testing.T) {
	f := newFakeGoogle(t, "at")
	c := testClient(t)
	got, err := c.googleTranslate(context.Background(), []string{"Cats sleep.", "Dogs run."})
	if err != nil || strings.Join(got, "|") != "译Cats sleep.|译Dogs run." {
		t.Fatalf("got %q, %v", got, err)
	}
	f.calls.Store(0)
	if _, err := c.googleTranslate(context.Background(), []string{"Again."}); err != nil || f.calls.Load() != 1 {
		t.Fatalf("the endpoint that answered was not tried first: %v, %d calls", err, f.calls.Load())
	}
}

func TestGoogleAllLimited(t *testing.T) {
	newFakeGoogle(t, "at", "gtx", "dict-chrome-ex")
	_, err := testClient(t).googleTranslate(context.Background(), []string{"Cats sleep."})
	if err == nil || !strings.Contains(err.Error(), "限流") {
		t.Fatalf("all limited reads as %v", err)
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

// fakeBing is Bing's translator: a page that hands out a session, and
// translations that want it back, cookies included.
type fakeBing struct {
	pages  atomic.Int32
	expire atomic.Bool // turn the first session down, as one that ran out
}

func newFakeBing(t *testing.T) *fakeBing {
	t.Helper()
	f := &fakeBing{}
	mux := http.NewServeMux()
	mux.HandleFunc("/translator", func(w http.ResponseWriter, r *http.Request) {
		n := f.pages.Add(1)
		http.SetCookie(w, &http.Cookie{Name: "MUID", Value: fmt.Sprint("m", n), Path: "/"})
		fmt.Fprintf(w, `<html><div data-iid="SERP.5001"></div><div id="rich_tta" data-iid="translator.5029"></div><script>_G={IG:"IG%d",EF:{}};`+
			`var params_AbusePreventionHelper = [1766800000000,"tok%d",3600000];</script></html>`, n, n)
	})
	mux.HandleFunc("/ttranslatev3", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		n := fmt.Sprint(f.pages.Load())
		cookie, _ := r.Cookie("MUID")
		ok := r.URL.Query().Get("IG") == "IG"+n && r.URL.Query().Get("IID") == "translator.5029" &&
			r.PostForm.Get("token") == "tok"+n && r.PostForm.Get("key") == "1766800000000" &&
			cookie != nil && cookie.Value == "m"+n && r.PostForm.Get("fromLang") == "auto-detect" &&
			r.PostForm.Get("to") == "zh-Hans"
		if !ok || (f.expire.Load() && n == "1") {
			fmt.Fprint(w, `{"statusCode":205}`)
			return
		}
		var lines []string
		for _, l := range strings.Split(r.PostForm.Get("text"), "\n") {
			lines = append(lines, "必"+l)
		}
		json.NewEncoder(w).Encode([]any{map[string]any{
			"detectedLanguage": map[string]any{"language": "en", "score": 1},
			"translations":     []any{map[string]string{"text": strings.Join(lines, "\n"), "to": "zh-Hans"}},
		}})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	old := bingTranslatorURL
	bingTranslatorURL = srv.URL + "/translator"
	reset := func() {
		bingSess.mu.Lock()
		bingSess.s = nil
		bingSess.mu.Unlock()
	}
	reset()
	t.Cleanup(func() { bingTranslatorURL = old; reset() })
	return f
}

func TestBingTranslatesAndRenewsItsSession(t *testing.T) {
	f := newFakeBing(t)
	f.expire.Store(true)
	c := testClient(t)
	got, err := c.bingTranslate(context.Background(), []string{"Cats sleep.", "Dogs run."})
	if err != nil || strings.Join(got, "|") != "必Cats sleep.|必Dogs run." {
		t.Fatalf("got %q, %v", got, err)
	}
	if f.pages.Load() != 2 {
		t.Fatalf("a turned-down session was not renewed: %d pages", f.pages.Load())
	}
	// The session is kept for the next translation.
	if _, err := c.bingTranslate(context.Background(), []string{"Again."}); err != nil || f.pages.Load() != 2 {
		t.Fatalf("session not kept: %v, %d pages", err, f.pages.Load())
	}
}

// TestEnginesInBothModes checks that each mode uses its own choice: an engine
// alone in 仅翻译 asks no model, and 翻译 + 解析 with all AI never asks the
// engine.
func TestEnginesInBothModes(t *testing.T) {
	g := newFakeGoogle(t)
	calls := &g.calls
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
