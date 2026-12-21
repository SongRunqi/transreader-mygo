package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

const vocabTimeLayout = "2006-01-02T15:04:05"

// vocabTestApp is an app whose word list holds leverage, added today and
// looked up twice, and nuance, added yesterday and never looked up.
func vocabTestApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	h, err := openHistory()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.close() })
	a := newTestApp()
	a.store = h
	a.vocab = newVocab(filepath.Join(t.TempDir(), "vocab.json"))
	now := time.Now()
	for _, e := range []vocabEntry{
		{Word: "leverage", ZH: "利用", Pos: "v.", Meaning: "use something to maximum advantage",
			Context: "Small teams can leverage existing models.", AddedAt: now.Format(vocabTimeLayout)},
		{Word: "nuance", ZH: "细微差别", Pos: "n.", Meaning: "a subtle difference in meaning",
			Context: "Translation still misses the nuance of idioms.", AddedAt: now.AddDate(0, 0, -1).Format(vocabTimeLayout)},
	} {
		if _, err := a.vocab.add(e); err != nil {
			t.Fatal(err)
		}
	}
	looked := wordResult{Word: "leverage", Phonetic: "/ˈlevərɪdʒ/", Source: "youdao", Meanings: []wordMeaning{
		{Pos: "v.", ZH: "利用；借助", Senses: []wordSense{{Definition: "use something to maximum advantage"}}},
		{Pos: "n.", ZH: "杠杆作用"},
	}}
	for i := 0; i < 2; i++ {
		if err := h.saveWordLookup(now, looked, "Chrome", ""); err != nil {
			t.Fatal(err)
		}
	}
	a.tab = tabVocab
	a.reloadVocab()
	return a
}

func wantTexts(t *testing.T, tt *ui.Tester, texts ...string) {
	t.Helper()
	for _, want := range texts {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

// TestVocabTwoPanes checks the list grouped by day beside the chosen word's
// whole entry, read from the history, and the sentence it was met in.
func TestVocabTwoPanes(t *testing.T) {
	a := vocabTestApp(t)
	tt := ui.NewTester(a.view, 900, 700)
	wantTexts(t, tt, "今天 · 1", "昨天 · 1", "/ˈlevərɪdʒ/", "杠杆作用", "在哪儿遇到的", "Chrome · 查过 2 次 · 今天加入")

	// A word never looked up shows what the list kept of it.
	if err := tt.Click("nuance"); err != nil {
		t.Fatal(err)
	}
	wantTexts(t, tt, "细微差别  —  a subtle difference in meaning", "昨天加入")
	if tt.HasText("/ˈlevərɪdʒ/") {
		t.Errorf("the entry still shows leverage: %q", tt.Texts())
	}

	// The arrow keys move the choice while the list has the focus.
	tt.Key(0, ui.KeyUp)
	wantTexts(t, tt, "/ˈlevərɪdʒ/")
}

// TestVocabSearchesTheSentence finds a word by the sentence it came from.
func TestVocabSearchesTheSentence(t *testing.T) {
	a := vocabTestApp(t)
	a.search = "idioms"
	tt := ui.NewTester(a.view, 900, 700)
	wantTexts(t, tt, "昨天 · 1", "细微差别  —  a subtle difference in meaning")
	if tt.HasText("今天 · 1") {
		t.Errorf("leverage matched idioms: %q", tt.Texts())
	}
}

// TestVocabRemoveCanBeUndone lets a word go from its entry's star and puts it
// back from the bar that offers it for a few seconds.
func TestVocabRemoveCanBeUndone(t *testing.T) {
	a := vocabTestApp(t)
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("已收藏，点击取消收藏"); err != nil {
		t.Fatal(err)
	}
	if a.isSaved("leverage") {
		t.Fatal("the star did not let leverage go")
	}
	// The next word is chosen, and the bar offers to undo.
	wantTexts(t, tt, "撤销移出", "细微差别  —  a subtle difference in meaning")
	if err := tt.Click("撤销移出"); err != nil {
		t.Fatal(err)
	}
	if !a.isSaved("leverage") {
		t.Fatal("undo did not put leverage back")
	}
	wantTexts(t, tt, "/ˈlevərɪdʒ/")
	if tt.HasText("撤销移出") {
		t.Errorf("the undo bar stayed: %q", tt.Texts())
	}
}

// TestVocabNarrowWindowShowsOnePane opens a word from the list and goes back.
func TestVocabNarrowWindowShowsOnePane(t *testing.T) {
	a := vocabTestApp(t)
	tt := ui.NewTester(a.view, 480, 700)
	if tt.HasText("在哪儿遇到的") {
		t.Fatalf("a narrow window shows the entry beside the list: %q", tt.Texts())
	}
	if err := tt.Click("leverage"); err != nil {
		t.Fatal(err)
	}
	wantTexts(t, tt, "返回词库", "在哪儿遇到的", "/ˈlevərɪdʒ/")
	if err := tt.Click("返回词库"); err != nil {
		t.Fatal(err)
	}
	wantTexts(t, tt, "今天 · 1", "昨天 · 1")
}

func TestGroupVocab(t *testing.T) {
	now := time.Date(2026, 12, 21, 16, 0, 0, 0, time.Local)
	day := func(d int) string { return now.AddDate(0, 0, -d).Format(vocabTimeLayout) }
	words := []vocabEntry{
		{Word: "a", AddedAt: day(0)}, {Word: "b", AddedAt: day(1)}, {Word: "c", AddedAt: day(3)},
		{Word: "d", AddedAt: day(7)}, {Word: "e", AddedAt: day(8)}, {Word: "f", AddedAt: "?"},
	}
	var got []string
	for _, g := range groupVocab(words, now) {
		var ws []string
		for _, w := range g.words {
			ws = append(ws, w.Word)
		}
		got = append(got, g.label+":"+strings.Join(ws, ""))
	}
	if want := "今天:a 昨天:b 最近 7 天:cd 更早:ef"; strings.Join(got, " ") != want {
		t.Errorf("groups %q, want %q", strings.Join(got, " "), want)
	}
}

func TestContextSpansMarksTheWord(t *testing.T) {
	for _, tc := range []struct{ ctx, word, hit string }{
		{"Small teams can leverage models.", "leverage", "leverage"},
		{"The old endpoint is deprecated.", "deprecate", "deprecated"},
		{"Attention mechanisms were proposed.", "mechanism", "mechanisms"},
		{"Nothing to see here.", "nuance", ""},
	} {
		spans := contextSpans(tc.ctx, tc.word, ui.Span{}, ui.Span{Weight: 600})
		got := ""
		var text strings.Builder
		for _, s := range spans {
			text.WriteString(s.Text)
			if s.Weight == 600 {
				got = s.Text
			}
		}
		if got != tc.hit || text.String() != tc.ctx {
			t.Errorf("%q in %q: marked %q, text %q", tc.word, tc.ctx, got, text.String())
		}
	}
}

// TestVocabDeleteKeyRemoves lets the chosen word go from the keyboard and
// chooses the next one.
func TestVocabDeleteKeyRemoves(t *testing.T) {
	a := vocabTestApp(t)
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("leverage"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	if a.isSaved("leverage") {
		t.Fatalf("backspace did not let leverage go: %q", tt.Texts())
	}
	wantTexts(t, tt, "撤销移出", "细微差别  —  a subtle difference in meaning")
}
