package main

import (
	"path/filepath"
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
	a.wordPop = &wordPopState{Open: true, Word: "presence", Result: &wordResult{
		Word: "presence", Phonetic: "/ˈprezns/", Source: "youdao",
		Meanings: []wordMeaning{{Pos: "n.", ZH: "存在；出席；在场"}},
	}}
	a.items = []*item{{
		ID: 1, Kind: kindTranslation, Text: "Her presence filled the room.", Source: "paste",
		Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: "Her presence filled the room.", ZH: "她的存在充满了房间。"}}},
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
		"250 people were killed in the blast.\u3000250 人在这次爆炸中丧生。",
		"detonation",
	} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	for _, unwanted := range []string{"N-COUNT", "V-T"} {
		if tt.HasText(unwanted) {
			t.Errorf("raw tag %q is still shown", unwanted)
		}
	}
}

// TestWordPopupShowsWhatFits checks the popup's lines and the count it leaves
// for the card.
func TestWordPopupShowsWhatFits(t *testing.T) {
	a := newTestApp()
	w := &wordResult{Word: "blast", Source: "youdao"}
	for _, pos := range []string{"N-COUNT", "V-T", "N-SING", "PHRASE"} {
		w.Meanings = append(w.Meanings, wordMeaning{Pos: pos, ZH: pos, Senses: []wordSense{{Definition: pos}}})
	}
	w.Meanings = append(w.Meanings, wordMeaning{Pos: "ADJ", ZH: "adj", Senses: []wordSense{{Definition: "adj"}}})
	a.wordPop = &wordPopState{Open: true, Word: "blast", Result: w}
	a.items = []*item{{
		ID: 1, Kind: kindTranslation, Text: "The blast burst.", Source: "paste", Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: "The blast burst.", ZH: "爆炸声。"}}},
	}}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("还有 2 个义项") {
		t.Errorf("no count of the rest: %q", tt.Texts())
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
	a.wordPop = &wordPopState{Open: true, Word: "eardrum", Result: w}
	a.items = []*item{{
		ID: 1, Kind: kindTranslation, Text: "The blast burst the eardrum.", Source: "paste", Status: "done", Started: time.Now(),
		cards: []*cardPart{{done: true, s: Sentence{EN: "The blast burst the eardrum.", ZH: "爆炸声震破了耳鼓。"}}},
	}}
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
