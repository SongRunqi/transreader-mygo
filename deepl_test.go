package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"transreader-go/internal/config"
)

// fakeDeepL is a DeepL API whose keys answer as the test sets: a quota a
// key has, a key that is invalid.
type fakeDeepL struct {
	mu      sync.Mutex
	limit   map[string]int64 // key -> character limit; missing is invalid
	used    map[string]int64
	calls   []string // the keys translate was called with, in order
	request deeplTranslateRequest
}

func newFakeDeepL(t *testing.T, limits map[string]int64) *fakeDeepL {
	t.Helper()
	f := &fakeDeepL{limit: limits, used: map[string]int64{}}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	deeplHostOverride = srv.URL
	t.Cleanup(func() { deeplHostOverride = "" })
	// Each test starts with nothing known of its keys.
	deeplKeys.mu.Lock()
	deeplKeys.states = map[string]*deeplKeyState{}
	deeplKeys.mu.Unlock()
	return f
}

func (f *fakeDeepL) serve(w http.ResponseWriter, r *http.Request) {
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "DeepL-Auth-Key ")
	f.mu.Lock()
	defer f.mu.Unlock()
	limit, ok := f.limit[key]
	if !ok {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"message":"Wrong endpoint"}`)
		return
	}
	switch r.URL.Path {
	case "/v2/usage":
		fmt.Fprintf(w, `{"character_count":%d,"character_limit":%d}`, f.used[key], limit)
	case "/v2/translate":
		f.calls = append(f.calls, key)
		var req deeplTranslateRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.request = req
		var chars int64
		for _, t := range req.Text {
			chars += int64(len([]rune(t)))
		}
		if f.used[key]+chars > limit {
			w.WriteHeader(456)
			fmt.Fprint(w, `{"message":"Quota exceeded"}`)
			return
		}
		f.used[key] += chars
		var out deeplTranslateResponse
		for _, t := range req.Text {
			out.Translations = append(out.Translations, struct {
				Text             string `json:"text"`
				BilledCharacters int64  `json:"billed_characters"`
			}{Text: "译：" + t, BilledCharacters: int64(len([]rune(t)))})
		}
		_ = json.NewEncoder(w).Encode(out)
	default:
		http.NotFound(w, r)
	}
}

func testClient(t *testing.T) *chatClient {
	t.Helper()
	client, err := newChatClient(&config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// TestDeepLSwitchesToTheNextKey checks that a key whose quota is used up
// hands over to the next one, and is tried last after that.
func TestDeepLSwitchesToTheNextKey(t *testing.T) {
	f := newFakeDeepL(t, map[string]int64{"a:fx": 5, "b:fx": 1000})
	client := testClient(t)
	got, err := client.deeplTranslate(context.Background(), []string{"a:fx", "b:fx"}, []string{"Hello world."}, "")
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(got) != 1 || got[0] != "译：Hello world." {
		t.Fatalf("got %q", got)
	}
	if strings.Join(f.calls, ",") != "a:fx,b:fx" {
		t.Fatalf("calls %v, want a then b", f.calls)
	}
	views := deeplKeys.views([]string{"a:fx", "b:fx"})
	if !views[0].Exhausted || views[1].Exhausted {
		t.Fatalf("states %+v", views)
	}
	// The used-up key now goes last.
	f.calls = nil
	if _, err := client.deeplTranslate(context.Background(), []string{"a:fx", "b:fx"}, []string{"Again."}, ""); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "b:fx" {
		t.Fatalf("calls %v, want b only", f.calls)
	}
}

// TestDeepLFailsWhenEveryKeyIsShort checks that the translation fails, and
// says why, when no key has the characters.
func TestDeepLFailsWhenEveryKeyIsShort(t *testing.T) {
	newFakeDeepL(t, map[string]int64{"a:fx": 3, "b:fx": 3})
	_, err := testClient(t).deeplTranslate(context.Background(), []string{"a:fx", "b:fx", "bad"}, []string{"Hello world."}, "")
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "所有 DeepL Key 都用不了") || !strings.Contains(msg, "额度用完") || !strings.Contains(msg, "无效") {
		t.Fatalf("message %q", msg)
	}
}

func TestDeepLNeedsAKey(t *testing.T) {
	_, err := testClient(t).deeplTranslate(context.Background(), nil, []string{"x"}, "")
	if !errors.Is(err, errDeepLNoKey) {
		t.Fatalf("got %v", err)
	}
}

// TestDeepLUsageCountsTranslations checks that the usage read from DeepL
// is kept current by the characters each translation is billed.
func TestDeepLUsageCountsTranslations(t *testing.T) {
	f := newFakeDeepL(t, map[string]int64{"a:fx": 500000})
	f.used["a:fx"] = 1000
	client := testClient(t)
	deeplKeys.refresh(context.Background(), client, []string{"a:fx"}, 0)
	if _, err := client.deeplTranslate(context.Background(), []string{"a:fx"}, []string{"Hello world."}, ""); err != nil {
		t.Fatal(err)
	}
	v := deeplKeys.views([]string{"a:fx"})[0]
	if !v.Known || v.Count != 1012 || v.Limit != 500000 || v.remaining() != 498988 {
		t.Fatalf("view %+v", v)
	}
	text, low := deeplSummary([]deeplKeyView{v})
	if text != "DeepL 剩余 49.9 万字符" || low {
		t.Fatalf("summary %q low=%v", text, low)
	}
	// A fresh refresh is skipped.
	f.used["a:fx"] = 9
	deeplKeys.refresh(context.Background(), client, []string{"a:fx"}, time.Minute)
	if deeplKeys.views([]string{"a:fx"})[0].Count != 1012 {
		t.Fatal("a refresh younger than minAge ran")
	}
}

func TestDeepLUsageState(t *testing.T) {
	no := deeplNoLimit
	keyCount, keyLimit := int64(40), int64(100)
	cases := []struct {
		name string
		in   deeplUsageResponse
		want deeplKeyState
	}{
		{"free", deeplUsageResponse{CharacterCount: 10, CharacterLimit: 500000}, deeplKeyState{Known: true, Count: 10, Limit: 500000}},
		{"free used up", deeplUsageResponse{CharacterCount: 500000, CharacterLimit: 500000}, deeplKeyState{Known: true, Count: 500000, Limit: 500000, Exhausted: true}},
		{"pro, no cost control", deeplUsageResponse{CharacterCount: 77, CharacterLimit: no, APIKeyCharacterLimit: &no}, deeplKeyState{Known: true, Count: 77, Limit: no, Unlimited: true}},
		{"pro, key limit", deeplUsageResponse{CharacterCount: 900, CharacterLimit: no, APIKeyCharacterCount: &keyCount, APIKeyCharacterLimit: &keyLimit}, deeplKeyState{Known: true, Count: 40, Limit: 100}},
	}
	for _, tc := range cases {
		if got := tc.in.usageState(); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestDeepLHosts(t *testing.T) {
	if deeplHostFor("abc:fx") != deeplFreeHost || deeplHostFor("abc") != deeplProHost {
		t.Fatal("hosts")
	}
	if maskKey("12345678-aaaa-bbbb-cccc-1234567890ab:fx") != "••••90ab" {
		t.Fatalf("mask %q", maskKey("12345678-aaaa-bbbb-cccc-1234567890ab:fx"))
	}
}

func TestFormatChars(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 字符", 3200: "3,200 字符", 10000: "1 万字符", 382000: "38.2 万字符", 123456789: "1.23 亿字符",
	} {
		if got := formatChars(n); got != want {
			t.Errorf("formatChars(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSplitSentences(t *testing.T) {
	cases := map[string][]string{
		"The study shows results. Dr. Smith agreed. Was it e.g. useful? Yes!": {
			"The study shows results.", "Dr. Smith agreed.", "Was it e.g. useful?", "Yes!",
		},
		"He said \"Stop.\" Then he left.":                               {"He said \"Stop.\"", "Then he left."},
		"A line\nwrapped in a PDF. Next one.\n\nNew para":               {"A line wrapped in a PDF.", "Next one.", "New para"},
		"Version 3.5 is out. The U.S. Army uses it.":                    {"Version 3.5 is out.", "The U.S. Army uses it."},
		"J. K. Rowling wrote it.":                                       {"J. K. Rowling wrote it."},
		"no punctuation here":                                           {"no punctuation here"},
		"The basics\nGet done ahead of Claude.":                         {"The basics", "Get done ahead of Claude."},
		"We use GitHub Actions and an iPhone.":                          {"We use GitHub Actions and an iPhone."},
		"Call fetchData to load the page.":                              {"Call fetchData to load the page."},
		"Intro.\nGetting started\nInstall it with npm.":                 {"Intro.", "Getting started", "Install it with npm."},
		"We trained the model on data from\nWikipedia and books.":       {"We trained the model on data from Wikipedia and books."},
		"A long line that wraps in the PDF and\nThe Next Line goes on.": {"A long line that wraps in the PDF and The Next Line goes on."},
	}
	for in, want := range cases {
		got := splitSentences(in)
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("splitSentences(%q)\n got %q\nwant %q", in, got, want)
		}
	}
}

// TestTranslateDeepLThenAnalyse checks the DeepL engine end to end: the
// translations arrive as finished sentences first, then the model revises
// each with its grammar, keeping DeepL's translation.
func TestTranslateDeepLThenAnalyse(t *testing.T) {
	f := newFakeDeepL(t, map[string]int64{"a:fx": 1000})
	var gotUser string
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		var req chatRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		gotUser = req.Messages[1].Content
		answer := `[{"en":"Cats sleep.","structure":"主谓","tense":"一般现在时","analysis":{"chunks":[{"role":"主语","en":"Cats","zh":"猫"},{"role":"谓语","en":"sleep","zh":"睡觉"}]},"tip":"t1"},` +
			`{"en":"Dogs run.","structure":"主谓","tense":"一般现在时","analysis":{"chunks":[{"role":"主语","en":"Dogs","zh":"狗"}]},"tip":"t2"}]`
		b, _ := json.Marshal(answer)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", b)
	})
	cfg.Engine = config.EngineDeepL
	cfg.DeepLKeys = []string{"a:fx"}
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var updates []StreamUpdate
	err = translate(context.Background(), cfg, client, "Cats sleep. Dogs run.", func(u StreamUpdate) { updates = append(updates, u) })
	if err != nil {
		t.Fatalf("translate: %v", err)
	}
	if len(updates) < 4 || updates[0].Final == nil || updates[0].Revise || updates[0].Final.ZH != "译：Cats sleep." {
		t.Fatalf("first update %+v", updates[0])
	}
	if f.request.Context != "Cats sleep. Dogs run." || f.request.TargetLang != "ZH-HANS" {
		t.Errorf("DeepL request %+v", f.request)
	}
	if !strings.Contains(gotUser, "译文：译：Dogs run.") {
		t.Errorf("model was asked %q", gotUser)
	}
	var revised []Sentence
	for _, u := range updates {
		if u.Revise && u.Final != nil {
			revised = append(revised, *u.Final)
		}
		if u.Revise && (u.HasEN || u.HasZH) {
			t.Errorf("a revision changed the text: %+v", u)
		}
	}
	if len(revised) != 2 || revised[1].ZH != "译：Dogs run." || revised[1].Tip != "t2" || len(revised[0].Analysis.Chunks) != 2 {
		t.Fatalf("revised %+v", revised)
	}

	// The CLI collects the same, the revisions replacing the translations.
	sentences, err := translateText(context.Background(), cfg, client, "Cats sleep. Dogs run.")
	if err != nil || len(sentences) != 2 || sentences[0].Tip != "t1" || sentences[0].ZH != "译：Cats sleep." {
		t.Fatalf("translateText: %v %+v", err, sentences)
	}
}

// TestTranslateDeepLKeepsTheTranslationWhenAnalysisFails checks that a
// model error leaves DeepL's sentences and reports only the analysis.
func TestTranslateDeepLKeepsTheTranslationWhenAnalysisFails(t *testing.T) {
	newFakeDeepL(t, map[string]int64{"a:fx": 1000})
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"bad key"}}`)
	})
	cfg.Engine = config.EngineDeepL
	cfg.DeepLKeys = []string{"a:fx"}
	client, _ := newChatClient(cfg)
	sentences, err := translateText(context.Background(), cfg, client, "Cats sleep.")
	var ae *analysisError
	if !errors.As(err, &ae) || len(sentences) != 1 || sentences[0].ZH != "译：Cats sleep." {
		t.Fatalf("got %v %+v", err, sentences)
	}
}

// TestTranslateDeepLWithoutAModel checks that without an AI key DeepL's
// translation is all there is, and no error.
func TestTranslateDeepLWithoutAModel(t *testing.T) {
	newFakeDeepL(t, map[string]int64{"a:fx": 1000})
	cfg := &config.Config{Engine: config.EngineDeepL, DeepLKeys: []string{"a:fx"}, APIKeys: map[string]string{}}
	sentences, err := translateText(context.Background(), cfg, testClient(t), "Cats sleep. Dogs run.")
	if err != nil || len(sentences) != 2 || sentences[1].ZH != "译：Dogs run." {
		t.Fatalf("got %v %+v", err, sentences)
	}
}
