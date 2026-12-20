package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCardSourceSentencesKeepTitlesAndAbbreviations(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{"Dr. Smith arrived late. He apologized to everyone.",
			[]string{"Dr. Smith arrived late.", "He apologized to everyone."}},
		{"We use tools, e.g. hammers. They help.",
			[]string{"We use tools, e.g. hammers.", "They help."}},
		{"The U.S. Army left. Others stayed.",
			[]string{"The U.S. Army left.", "Others stayed."}},
		{"J. K. Rowling wrote it. It sold well.",
			[]string{"J. K. Rowling wrote it.", "It sold well."}},
		{`He said "Stop." Then he left.`,
			[]string{`He said "Stop."`, "Then he left."}},
		{"Is it far? Not at all! Let's go.",
			[]string{"Is it far?", "Not at all!", "Let's go."}},
	} {
		if got := cardSourceSentences(tc.text); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q split into %q, want %q", tc.text, got, tc.want)
		}
	}
}

// TestCardRowsFollowTheModel checks that what the card guessed about the
// selection's sentences gives way to the model's own: a guess that cut one
// sentence in two is mended as the model writes it, and leaves nothing
// behind once the model is done.
func TestCardRowsFollowTheModel(t *testing.T) {
	// "Gen." is no abbreviation the card knows, so it guesses three.
	sel := "Gen. Smith arrived late. He apologized to everyone."
	if got := cardSourceSentences(sel); len(got) != 3 {
		t.Fatalf("the guess this test relies on changed: %q", got)
	}

	// Before the model starts: every guessed sentence waits.
	plan := planCardRows(sel, nil, "", false)
	if len(plan.pending) != 3 {
		t.Errorf("rows before the model starts: %q", plan.pending)
	}

	// The first sentence runs past the guessed stop: its row takes both.
	plan = planCardRows(sel, nil, "Gen. Smith arr", true)
	if plan.streamEN != "Gen. Smith arrived late." ||
		!reflect.DeepEqual(plan.pending, []string{"He apologized to everyone."}) {
		t.Errorf("rows while the first sentence streams: %+v", plan)
	}

	// Once it is finished, only the rest of the selection waits.
	plan = planCardRows(sel, []string{"Gen. Smith arrived late."}, "", false)
	if !reflect.DeepEqual(plan.pending, []string{"He apologized to everyone."}) {
		t.Errorf("rows after the first sentence: %+v", plan)
	}

	// The model's own punctuation and quotes do not matter.
	plan = planCardRows(sel, []string{"Gen Smith arrived late", "“He apologized to everyone.”"}, "", false)
	if len(plan.pending) != 0 {
		t.Errorf("rows once every sentence is finished: %+v", plan)
	}
}

// TestResultCardHasNoExtraSentenceAtTheEnd is the card the user saw: two
// sentences the card guessed as three showed a third row with its English
// again, a bar and 第 3/3 句, and kept the English once the bar went.
func TestResultCardHasNoExtraSentenceAtTheEnd(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	sel := "Gen. Smith arrived late. He apologized to everyone."
	p0 := &cardPart{s: Sentence{EN: "Gen. Smith", ZH: ""}}
	it := &item{ID: 9, Kind: kindTranslation, Text: sel, Source: "selection", Status: "loading", inCard: true,
		cards: []*cardPart{p0}}
	a.items = []*item{it}
	a.card = &resultCard{Sel: barSelection{Text: sel}, Item: it}
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	if !tt.HasText("翻译中 · 第 1/2 句") {
		t.Errorf("status while the first sentence streams: %q", tt.Texts())
	}

	p0.done, p0.s = true, Sentence{EN: "Gen. Smith arrived late.", ZH: "史密斯将军来晚了。"}
	p1 := &cardPart{done: true, s: Sentence{EN: "He apologized to everyone.", ZH: "他向大家道了歉。"}}
	it.cards = append(it.cards, p1)
	tt.Frame()
	if !tt.HasText("翻译中 · 第 2/2 句") {
		t.Errorf("status with both sentences in: %q", tt.Texts())
	}
	if n := countWord(tt, "apologized"); n != 1 {
		t.Errorf("the second sentence's English shows %d times: %q", n, tt.Texts())
	}
	before := a.cardH

	it.Status = "done"
	for i := 0; i < 8; i++ {
		tt.Frame()
		tt.Advance(60 * time.Millisecond)
	}
	if n := countWord(tt, "apologized"); n != 1 {
		t.Errorf("once done the second sentence's English shows %d times: %q", n, tt.Texts())
	}
	if a.cardH != before {
		t.Errorf("the card changed height when the translation ended: %d, was %d", a.cardH, before)
	}
}

func countWord(tt *ui.Tester, word string) int {
	n := 0
	for _, s := range tt.Texts() {
		if s == word {
			n++
		}
	}
	return n
}

// TestMainHeaderProgressStaysOnOneLine checks the main window's header as
// its progress grows from 翻译中… to the count of sentences: the row grew to
// the new words over a moment, laying them out narrower on the way, and 句
// wrapped onto a second line out of the header.
func TestMainHeaderProgressStaysOnOneLine(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	it := &item{ID: 3, Kind: kindTranslation, Text: "Short one", Source: "selection", Status: "loading"}
	a.items = []*item{it}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("翻译中…") {
		t.Fatalf("header before the count: %q", tt.Texts())
	}
	it.Text = "The goal is not to win. It is to learn."
	it.cards = []*cardPart{{done: true, s: Sentence{EN: "The goal is not to win.", ZH: "目标不是赢。"}}, {s: Sentence{EN: "It is"}}}
	tt.Frame()
	checkOneLine(t, tt, "翻译中 · 第 2/2 句")
}

// TestCardProgressStaysOnOneLine is the same for the card's head.
func TestCardProgressStaysOnOneLine(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	sel := "The goal is not to win. It is to learn."
	it := &item{ID: 4, Kind: kindTranslation, Text: "Short", Source: "selection", Status: "loading", inCard: true}
	a.items = []*item{it}
	a.card = &resultCard{Sel: barSelection{Text: "Short"}, Item: it}
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	a.card.Sel.Text, it.Text = sel, sel
	tt.Frame()
	checkOneLine(t, tt, "翻译中 · 第 1/2 句")
}

func checkOneLine(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	r, ok := tt.Find(label)
	if !ok {
		t.Fatalf("no %q in %q", label, tt.Texts())
	}
	if r.H > 20 || r.W < 70 {
		t.Errorf("%q is laid out %.0f wide and %.0f tall, not on one line", label, r.W, r.H)
	}
}
