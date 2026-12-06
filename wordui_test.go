package main

import (
	"math"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// TestStarMarksSavedWord checks the mark that keeps a word: hollow while the
// word is loose, gold and solid once it is in the vocabulary, and a click
// either way moves it.
func TestStarMarksSavedWord(t *testing.T) {
	a := newTestApp()
	a.vocab = newVocab(filepath.Join(t.TempDir(), "vocab.json"))
	a.reloadVocab()
	it := &item{
		ID: 1, Kind: kindTranslation, Text: "Her presence filled the room.", Source: "paste",
		Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: "Her presence filled the room.", ZH: "她的存在充满了房间。"}}},
	}
	a.items = []*item{it}
	a.wordPop = &wordPopState{Open: true, Word: "presence", Item: it, Token: 1, Result: &wordResult{
		Word: "presence", Phonetic: "/ˈprezns/", Source: "youdao",
		Meanings: []wordMeaning{{Pos: "n.", ZH: "存在；出席；在场"}},
	}}

	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("收藏到词库") {
		t.Fatalf("no hollow star: %q", tt.Texts())
	}
	if err := tt.Click("收藏到词库"); err != nil {
		t.Fatal(err)
	}
	if !a.isSaved("presence") || !tt.HasText("已收藏，点击取消收藏") {
		t.Errorf("word was not kept: %q", tt.Texts())
	}
	if err := tt.Click("已收藏，点击取消收藏"); err != nil {
		t.Fatal(err)
	}
	if a.isSaved("presence") || !tt.HasText("收藏到词库") {
		t.Errorf("word was not let go: %q", tt.Texts())
	}
}

// TestWordEntryReadsAsADictionary checks the gloss layout: the part of speech
// in the margin, the Chinese meaning with the English definition after it, and
// examples hung under a dot — not the Collins tags and chips it replaced.
func TestWordEntryReadsAsADictionary(t *testing.T) {
	a := newTestApp()
	a.items = []*item{{
		ID: 1, Kind: kindWord, Text: "blast", Source: "selection", Status: "done", Started: time.Now(),
		Word: &wordResult{
			Word: "blast", Phonetic: "US /blæst/", Source: "youdao",
			Meanings: []wordMeaning{
				{Pos: "N-COUNT", ZH: "爆炸；冲击波", Senses: []wordSense{{
					Definition: "a big explosion, especially one caused by a bomb",
					Examples:   []wordExample{{EN: "250 people were killed in the blast.", ZH: "250 人在这次爆炸中丧生。"}},
				}}},
				{Pos: "V-T", ZH: "炸毁；爆破", Senses: []wordSense{{Definition: "to destroy something with explosives"}}},
			},
			Synonyms: []string{"detonation"},
		},
	}}
	tt := ui.NewTester(a.view, 900, 560)
	for _, want := range []string{
		"n.",
		"v.",
		"爆炸；冲击波  —  a big explosion, especially one caused by a bomb",
		"炸毁；爆破  —  to destroy something with explosives",
		"例句 1",
		"detonation",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"N-COUNT", "V-T", "250 people were killed in the blast.\u3000250 人在这次爆炸中丧生。"} {
		if tt.HasText(unwanted) {
			t.Errorf("raw tag %q is still shown", unwanted)
		}
	}
}

// TestWordPopupShowsEverySense checks the popup keeps all the meanings it has,
// scrolling them, rather than promising the rest in a card that is not there.
func TestWordPopupShowsEverySense(t *testing.T) {
	a := newTestApp()
	w := &wordResult{Word: "blast", Source: "youdao"}
	for _, pos := range []string{"N-COUNT", "V-T", "N-SING", "PHRASE", "ADJ"} {
		w.Meanings = append(w.Meanings, wordMeaning{Pos: pos, ZH: pos, Senses: []wordSense{{Definition: pos}}})
	}
	it := &item{
		ID: 1, Kind: kindTranslation, Text: "The blast burst.", Source: "paste", Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: "The blast burst.", ZH: "爆炸声。"}}},
	}
	a.items = []*item{it}
	a.wordPop = &wordPopState{Open: true, Word: "blast", Item: it, Token: 1, Result: w}
	tt := ui.NewTester(a.view, 900, 700)
	for _, pos := range []string{"n.", "v.", "phr.", "adj."} {
		if !tt.HasText(pos) {
			t.Errorf("missing the %q sense: %q", pos, tt.Texts())
		}
	}
	for _, texts := range tt.Texts() {
		if strings.HasPrefix(texts, "还有") {
			t.Errorf("popup still holds back senses: %q", texts)
		}
	}
}

// TestWordPopupFitsTheWindow checks the popup never grows past the window it
// hangs in: its meanings scroll under the head instead.
func TestWordPopupFitsTheWindow(t *testing.T) {
	a := newTestApp()
	w := &wordResult{Word: "blast", Source: "youdao"}
	for _, pos := range []string{"N-COUNT", "V-T", "N-SING", "PHRASE", "ADJ"} {
		w.Meanings = append(w.Meanings, wordMeaning{Pos: pos, ZH: pos, Senses: []wordSense{{
			Definition: "a meaning long enough to take a line of its own in the popup",
			Examples:   []wordExample{{EN: "An example sentence with the word blast in it.", ZH: "一个包含 blast 的例句。"}},
		}}})
	}
	it := &item{
		ID: 1, Kind: kindTranslation, Text: "The blast burst the eardrum.", Source: "paste", Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: "The blast burst the eardrum.", ZH: "爆炸声震破了耳鼓。"}}},
	}
	a.items = []*item{it}
	a.wordPop = &wordPopState{Open: true, Word: "eardrum", Item: it, Token: 4, Result: w}
	tt := ui.NewTester(a.view, 900, 400)
	tt.SetSize(900, 400)
	var popup *ui.AccessInfo
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RolePopup {
			n := n
			popup = &n
		}
	}
	if popup == nil {
		t.Fatalf("no popup drawn: %q", tt.Texts())
	}
	if popup.Bounds.Y < 0 || popup.Bounds.Y+popup.Bounds.H > 400 {
		t.Fatalf("popup %+v does not fit the 400pt window", popup.Bounds)
	}
}

// TestExamplesStayFoldedUntilAsked checks that the example sentences are out
// of the way by default and open, and fold back, on a click.
func TestExamplesStayFoldedUntilAsked(t *testing.T) {
	a := newTestApp()
	a.items = []*item{{
		ID: 1, Kind: kindWord, Text: "blast", Source: "selection", Status: "done", Started: time.Now(),
		Word: &wordResult{Word: "blast", Source: "youdao", Meanings: []wordMeaning{{
			Pos: "N-COUNT", ZH: "爆炸；冲击波",
			Senses: []wordSense{
				{Definition: "a big explosion", Examples: []wordExample{{EN: "250 people were killed in the blast.", ZH: "250 人在这次爆炸中丧生。"}}},
				{Definition: "a strong movement of air", Examples: []wordExample{{EN: "A blast of cold air hit him.", ZH: "一股冷风扑面而来。"}}},
			},
		}}},
	}}
	tt := ui.NewTester(a.view, 900, 700)
	first := "250 people were killed in the blast.\u3000250 人在这次爆炸中丧生。"
	if tt.HasText(first) {
		t.Fatalf("examples show before being asked for: %q", tt.Texts())
	}
	if !tt.HasText("例句 2") {
		t.Fatalf("no way to open the examples: %q", tt.Texts())
	}
	if err := tt.Click("例句 2"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText(first) || !tt.HasText("收起例句 2") {
		t.Fatalf("examples did not open: %q", tt.Texts())
	}
	if err := tt.Click("收起例句 2"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText(first) {
		t.Fatalf("examples did not fold back: %q", tt.Texts())
	}
}

// TestPopupOpensWhenTheWordIsRead checks that a quick lookup opens the popup
// fully formed — no loading panel that then jumps — and that a slow one keeps
// the word in the same place when the meanings arrive.
func TestPopupOpensWhenTheWordIsRead(t *testing.T) {
	a := newTestApp()
	sentence := "The study shows that attention mechanisms matter."
	it := &item{
		ID: 1, Kind: kindTranslation, Text: sentence, Source: "selection", Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: sentence, ZH: "该研究表明……"}}},
	}
	a.items = []*item{it}
	pop := &wordPopState{Open: true, Word: "study", Item: it, Token: 1, Loading: true}
	a.wordPop = pop
	tt := ui.NewTester(a.view, 900, 700)

	popup := func() (ui.Rect, bool) {
		for _, n := range tt.AccessAll() {
			if n.Role == ui.RolePopup {
				return n.Bounds, true
			}
		}
		return ui.Rect{}, false
	}
	if _, ok := popup(); ok {
		t.Fatal("the popup opened before the answer arrived")
	}

	pop.Slow = true
	a.refresh()
	tt.SetSize(900, 700)
	slowPopup, ok := popup()
	if !ok {
		t.Fatal("a slow lookup shows no progress at all")
	}

	pop.Slow, pop.Loading = false, false
	pop.Result = &wordResult{Word: "study", Phonetic: "/ˈstʌdi/", Source: "youdao", Meanings: []wordMeaning{
		{Pos: "N-COUNT", ZH: "研究；学习", Senses: []wordSense{{Definition: "the activity of learning"}}},
	}}
	a.refresh()
	tt.SetSize(900, 700)

	headerX := func(within ui.Rect) float32 {
		for _, n := range tt.AccessAll() {
			if n.Name == "study" && n.Bounds.Y >= within.Y && n.Bounds.Y < within.Y+within.H {
				return n.Bounds.X
			}
		}
		return -1
	}
	first := headerX(slowPopup)
	if first < 60 {
		t.Fatalf("the slow popup's word sits at x=%.1f, against the panel's edge", first)
	}
	full, ok := popup()
	if !ok {
		t.Fatal("the popup closed when the meanings arrived")
	}
	if next := headerX(full); math.Abs(float64(next-first)) > 0.5 {
		t.Errorf("word moved from x=%.1f to x=%.1f when the meanings arrived", first, next)
	}
}

// TestWordPopupHangsFromTheClickedWordOnly checks that a word repeated in
// other sentences does not raise a popup of its own: the lookup belongs to the
// occurrence that was clicked.
func TestWordPopupHangsFromTheClickedWordOnly(t *testing.T) {
	a := newTestApp()
	it := &item{
		ID: 1, Kind: kindTranslation, Text: "The blast burst. A second blast followed.",
		Source: "paste", Status: "done", Started: time.Now(),
		cards: []*cardPart{
			{done: true, s: Sentence{EN: "The blast burst.", ZH: "爆炸声。"}},
			{done: true, s: Sentence{EN: "A second blast followed.", ZH: "随后又是一声爆炸。"}},
		},
	}
	a.items = []*item{it}
	a.wordPop = &wordPopState{Open: true, Word: "blast", Item: it, Token: 1, Result: &wordResult{
		Word: "blast", Source: "youdao",
		Meanings: []wordMeaning{{Pos: "n.", ZH: "爆炸"}},
	}}
	tt := ui.NewTester(a.view, 900, 700)
	popups := 0
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RolePopup {
			popups++
		}
	}
	if popups != 1 {
		t.Fatalf("%d popups drawn for one clicked word", popups)
	}
}
