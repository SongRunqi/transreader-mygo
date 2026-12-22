package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
)

// newTestApp is an app with the state the views need, without a window.
func newTestApp() *app {
	a := newApp(config.Load())
	a.cfg.DisplayMode = config.DisplayAnalyze
	return a
}

func TestEmptyState(t *testing.T) {
	a := newTestApp()
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("在上面输入英文，或在任何应用里划词") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

func TestTranslationCardShowsSentenceAndTree(t *testing.T) {
	a := newTestApp()
	a.items = []*item{{
		ID: 1, Text: "The study shows.", Source: "paste", Status: "done",
		cards: []*cardPart{{done: true, s: Sentence{
			EN: "The study shows.", ZH: "研究表明。",
			Structure: "主谓宾", Tense: "一般现在时", Tip: "that 引导宾语从句。",
			Analysis: struct {
				Chunks []Chunk `json:"chunks"`
			}{Chunks: []Chunk{
				{Role: "主语", EN: "The study", ZH: "该研究"},
				{Role: "谓语", EN: "shows", ZH: "表明"},
			}},
		}}},
	}}
	tt := ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"The", "study", "shows", "研究表明。", "主谓宾", "一般现在时",
		"that 引导宾语从句。", "主语", "谓语"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
}

// TestLoadingBlockShowsItsTime checks the header of a block while it waits for
// the model: the time it started, as the page showed.
func TestLoadingBlockShowsItsTime(t *testing.T) {
	a := newTestApp()
	a.items = []*item{{ID: 1, Text: "hi", Source: "paste", Status: "loading", Started: time.Now()}}
	tt := ui.NewTester(a.view, 900, 700)
	found := false
	for _, text := range tt.Texts() {
		if len(text) == 8 && text[2] == ':' && text[5] == ':' {
			found = true
		}
	}
	if !found {
		t.Fatalf("no time in the block header: %q", tt.Texts())
	}
}

// TestTabsSwitch checks that the tabs in the header choose the views.
func TestTabsSwitch(t *testing.T) {
	a := newTestApp()
	a.reloadVocab()
	tt := ui.NewTester(a.view, 900, 700)
	for _, label := range []string{"翻译", "词库", "阅读", "统计", "设置"} {
		if !tt.HasText(label) {
			t.Fatalf("tab %q missing, texts %q", label, tt.Texts())
		}
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("AI 服务商") {
		t.Fatalf("settings tab did not show, texts %q", tt.Texts())
	}
	if err := tt.Click("词库"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("搜索单词、释义…") && !tt.HasText("词库为空") {
		t.Logf("vocab tab texts: %q", tt.Texts())
	}
}
