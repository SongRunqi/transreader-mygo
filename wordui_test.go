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
