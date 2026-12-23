package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"transreader-go/internal/config"
)

// grammarCase is one sentence of testdata/grammar_cases.json and what its
// analysis must show. The sentences are kept out of the prompt: they check
// that the prompt's method works on grammar its examples do not show.
type grammarCase struct {
	Text string `json:"text"`
	// Sentences is how many items the text must come back as; 0 means one.
	Sentences int `json:"sentences"`
	// Expect holds the checks for each item, in order.
	Expect []grammarExpect `json:"expect"`
	// DeepL, when set, replaces Sentences and Expect with the DeepL engine:
	// there the app cuts the sentences before the model sees them, so text
	// glued together stays one item and only the tip can say so.
	DeepL *struct {
		Sentences int             `json:"sentences"`
		Expect    []grammarExpect `json:"expect"`
	} `json:"deepl"`
}

type grammarExpect struct {
	TenseHas     string `json:"tense_has"`
	StructureHas string `json:"structure_has"`
	// AnyHas must be in the structure, the tense or the tip.
	AnyHas string `json:"any_has"`
	ZHHas  string `json:"zh_has"`
	// Roles maps a leaf's English to text its role must contain; NotRoles
	// to text it must not. A leaf matches by its words, ignoring case and
	// punctuation at its ends.
	Roles    map[string]string `json:"roles"`
	NotRoles map[string]string `json:"not_roles"`
}

func loadGrammarCases(t *testing.T) []grammarCase {
	t.Helper()
	data, err := os.ReadFile("testdata/grammar_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []grammarCase
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatalf("grammar_cases.json: %v", err)
	}
	return cases
}

// TestGrammarCasesAreWellFormed checks the case file itself, so a typo in it
// shows here rather than as a model's mistake: every leaf a check names is in
// the text, and no case asks for more items than it expects to come back.
func TestGrammarCasesAreWellFormed(t *testing.T) {
	cases := loadGrammarCases(t)
	if len(cases) < 20 {
		t.Errorf("%d cases, want at least 20", len(cases))
	}
	for _, c := range cases {
		want := c.Sentences
		if want == 0 {
			want = 1
		}
		if len(c.Expect) > want {
			t.Errorf("%q: %d expectations for %d items", c.Text, len(c.Expect), want)
		}
		for _, e := range c.Expect {
			for _, m := range []map[string]string{e.Roles, e.NotRoles} {
				for leaf := range m {
					if !strings.Contains(strings.ToLower(c.Text), strings.ToLower(leaf)) {
						t.Errorf("%q: names %q, which is not in the text", c.Text, leaf)
					}
				}
			}
		}
	}
	// The one sentence the user reported is also an example; the rest stay
	// out of the prompt, so passing them means the method works.
	for _, c := range cases {
		if c.Text != "Let's discuss it tomorrow." && strings.Contains(promptRead, c.Text) {
			t.Errorf("%q is in the prompt", c.Text)
		}
	}
}

// leafKey is how a check names a leaf: its words in lower case.
func leafKey(s string) string {
	return strings.ToLower(strings.Trim(strings.TrimSpace(s), ".,;:!?\"“”"))
}

// checkGrammar reports what an analysis gets wrong against one expectation.
func checkGrammar(s Sentence, e grammarExpect) []string {
	var bad []string
	has := func(field, got, want string) {
		if want != "" && !strings.Contains(got, want) {
			bad = append(bad, field+" "+strconvQuote(got)+" 缺少「"+want+"」")
		}
	}
	has("tense", s.Tense, e.TenseHas)
	has("structure", s.Structure, e.StructureHas)
	has("structure/tense/tip", s.Structure+" "+s.Tense+" "+s.Tip, e.AnyHas)
	has("zh", s.ZH, e.ZHHas)
	roles := map[string][]string{}
	var walk func([]Chunk)
	walk = func(cs []Chunk) {
		for _, ch := range cs {
			if len(ch.Children) > 0 {
				walk(ch.Children)
				continue
			}
			k := leafKey(ch.EN)
			roles[k] = append(roles[k], ch.Role)
		}
	}
	walk(s.Analysis.Chunks)
	for leaf, want := range e.Roles {
		got, ok := roles[leafKey(leaf)]
		if !ok {
			bad = append(bad, "没有叶子 "+strconvQuote(leaf))
			continue
		}
		if !strings.Contains(strings.Join(got, "/"), want) {
			bad = append(bad, strconvQuote(leaf)+" 标成 "+strings.Join(got, "/")+"，应含「"+want+"」")
		}
	}
	for leaf, not := range e.NotRoles {
		for _, r := range roles[leafKey(leaf)] {
			if strings.Contains(r, not) {
				bad = append(bad, strconvQuote(leaf)+" 不该标成 "+r)
			}
		}
	}
	return bad
}

func strconvQuote(s string) string { b, _ := json.Marshal(s); return string(b) }

// TestGrammarCasesLive sends every case to the provider in the config, in
// 分析, the way the app does, and reports each analysis that misses a check.
// It runs only when asked, as it spends the reader's own key:
//
//	TR_GRAMMAR_LIVE=1 go test -run TestGrammarCasesLive -v .
//
// TR_GRAMMAR_CASE runs only the cases whose text contains it,
// TR_GRAMMAR_ENGINE=ai or deepl overrides the engine in the config, and
// TR_CONFIG_DIR picks another config, as it does for the app.
func TestGrammarCasesLive(t *testing.T) {
	if os.Getenv("TR_GRAMMAR_LIVE") == "" {
		t.Skip("set TR_GRAMMAR_LIVE=1 to run the grammar cases against the configured provider")
	}
	cfg := config.Load()
	cfg.DisplayMode = config.DisplayAnalyze
	cfg.SystemPrompt = nil
	switch e := os.Getenv("TR_GRAMMAR_ENGINE"); e {
	case config.EngineAI, config.EngineDeepL:
		cfg.Engine = e
	case "":
	default:
		t.Fatalf("TR_GRAMMAR_ENGINE is ai or deepl, not %q", e)
	}
	roles := promptRoles()
	unsure := 0
	if !cfg.AIReady() {
		t.Fatal("no model configured: set a provider and key in the app's settings first")
	}
	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("provider %s, model %s, engine %s", cfg.ProviderName(), cfg.Model(), cfg.Engine)
	failed := 0
	only := os.Getenv("TR_GRAMMAR_CASE")
	ran := 0
	for _, c := range loadGrammarCases(t) {
		if only != "" && !strings.Contains(c.Text, only) {
			continue
		}
		ran++
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		got := map[int]Sentence{}
		err := translate(ctx, cfg, client, c.Text, func(u StreamUpdate) {
			if u.Final != nil {
				got[u.Idx] = *u.Final
			}
		})
		cancel()
		if err != nil {
			t.Errorf("%q: %v", c.Text, err)
			failed++
			continue
		}
		if cfg.UseDeepL() && c.DeepL != nil {
			c.Sentences, c.Expect = c.DeepL.Sentences, c.DeepL.Expect
		}
		want := c.Sentences
		if want == 0 {
			want = 1
		}
		var bad []string
		if len(got) != want {
			bad = append(bad, fmt.Sprintf("分成了 %d 项，应为 %d 项", len(got), want))
		}
		for i, e := range c.Expect {
			s, ok := got[i]
			if !ok {
				continue
			}
			bad = append(bad, checkGrammar(s, e)...)
		}
		for _, s := range got {
			bad = append(bad, unlistedRoles(s.Analysis.Chunks, roles)...)
			if s.Uncertain != "" {
				unsure++
				t.Logf("  拿不准 %q：%s", s.EN, s.Uncertain)
			}
		}
		if len(bad) > 0 {
			failed++
			out, _ := json.MarshalIndent(got, "", "  ")
			t.Errorf("✗ %q\n  %s\n%s", c.Text, strings.Join(bad, "\n  "), out)
		} else {
			t.Logf("✓ %q", c.Text)
		}
	}
	t.Logf("%d of %d cases missed a check; %d sentences marked uncertain", failed, ran, unsure)
}

// TestCheckGrammarCatchesTheReportedMistake runs the checks on the analysis
// the user reported for "Let's discuss it tomorrow" and on the right one.
func TestCheckGrammarCatchesTheReportedMistake(t *testing.T) {
	e := loadGrammarCases(t)[0].Expect[0]
	var wrong Sentence
	wrong.Tense = "一般现在时（表将来，用祈使句提出建议）"
	wrong.Analysis.Chunks = []Chunk{
		{Role: "主语+谓语（祈使建议）", EN: "Let's"}, {Role: "谓语", EN: "discuss"},
		{Role: "宾语", EN: "it"}, {Role: "时间状语", EN: "tomorrow"},
	}
	if bad := checkGrammar(wrong, e); len(bad) < 2 {
		t.Errorf("the reported analysis passes: %v", bad)
	}
	for _, s := range promptExample(t, promptRead) {
		if s.EN == "Let's discuss it tomorrow." {
			if bad := checkGrammar(s, e); len(bad) > 0 {
				t.Errorf("the prompt's own example fails: %v", bad)
			}
		}
	}
}

// unlistedRoles reports role names the analysis used that the prompt does
// not list.
func unlistedRoles(chunks []Chunk, roles map[string]bool) []string {
	var bad []string
	for _, ch := range chunks {
		if !roles[ch.Role] {
			bad = append(bad, "成分名「"+ch.Role+"」不在列表里")
		}
		bad = append(bad, unlistedRoles(ch.Children, roles)...)
	}
	return bad
}
