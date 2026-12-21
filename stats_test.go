package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func relativeSentence() Sentence {
	s := Sentence{
		EN:        "Attention mechanisms, which were first proposed for translation, have become essential.",
		ZH:        "注意力机制最初为翻译提出，如今已不可或缺。",
		Structure: "主谓表（内嵌非限制性定语从句）",
		Tense:     "现在完成时",
	}
	s.Analysis.Chunks = []Chunk{
		{Role: "主语", EN: "Attention mechanisms", ZH: "注意力机制"},
		{Role: "定语从句", Children: []Chunk{
			{Role: "引导词", EN: "which", ZH: "（关系代词）"},
			{Role: "谓语", EN: "were first proposed", ZH: "最初被提出"},
			{Role: "目的状语", EN: "for translation", ZH: "为翻译"},
		}},
		{Role: "谓语", EN: "have become", ZH: "已成为"},
		{Role: "表语", EN: "essential.", ZH: "不可或缺的"},
	}
	return s
}

// TestExampleForMarksTheChunk splits a sentence around the chunk that names
// the grammar point, across the commas its leaves leave out.
func TestExampleForMarksTheChunk(t *testing.T) {
	s := relativeSentence()
	ex := exampleFor(s, "clause_relative")
	if ex.Mark != "which were first proposed for translation" {
		t.Fatalf("mark = %q", ex.Mark)
	}
	if ex.Before+ex.Mark+ex.After != s.EN {
		t.Fatalf("parts do not make the sentence: %q + %q + %q", ex.Before, ex.Mark, ex.After)
	}
	if ex := exampleFor(s, "tense_present_perfect"); ex.Mark != "have become" {
		t.Fatalf("tense marks %q, want the predicate", ex.Mark)
	}
	if ex := exampleFor(s, "inversion"); ex.Mark != "" || ex.Before != s.EN {
		t.Fatalf("a point no chunk names marks %q", ex.Mark)
	}
}

// TestInsightsCountsAPeriod counts saved translations into grammar points,
// tenses, daily sentences and words looked up more than once.
func TestInsightsCountsAPeriod(t *testing.T) {
	h := tempHistory(t)
	now := time.Now()
	for i := 0; i < 3; i++ {
		if _, err := h.saveTranslation(now, []Sentence{relativeSentence()}, "Safari", "", time.Second); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ {
		if err := h.saveWordLookup(now, wordResult{Word: "ubiquitous"}, "", ""); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.saveWordLookup(now, wordResult{Word: "once"}, "", ""); err != nil {
		t.Fatal(err)
	}
	d, err := h.insights(0, now, []string{now.Format("2006-01-02T15:04:05"), "2020-01-01T00:00:00"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Translations != 3 || d.Sentences != 3 || d.Lookups != 3 || d.Saved != 1 {
		t.Fatalf("totals %+v", d)
	}
	if len(d.Daily) != 7 || d.Daily[6] != 3 {
		t.Fatalf("daily %v, want 3 sentences today", d.Daily)
	}
	var rel *statsTag
	for i := range d.Tags {
		if d.Tags[i].Key == "clause_relative" {
			rel = &d.Tags[i]
		}
		if strings.HasPrefix(d.Tags[i].Key, "tense_") {
			t.Fatalf("tense %q listed with the grammar points", d.Tags[i].Key)
		}
	}
	if rel == nil || rel.Count != 3 || len(rel.Examples) != 3 || rel.Examples[0].Mark == "" {
		t.Fatalf("relative clause %+v", rel)
	}
	if len(d.Tenses) == 0 || d.Tenses[0].Label != "现在完成时" {
		t.Fatalf("tenses %+v", d.Tenses)
	}
	if len(d.Words) != 1 || d.Words[0].Word != "ubiquitous" || d.Words[0].Count != 2 {
		t.Fatalf("words %+v", d.Words)
	}
}

func sampleInsights() *statsInsights {
	d := &statsInsights{Translations: 238, Sentences: 671, Lookups: 129, Saved: 40, Daily: make([]int, 30)}
	for i := range d.Daily {
		d.Daily[i] = i % 7
	}
	d.Tags = []statsTag{
		{Key: "clause_relative", Label: "定语从句", Count: 86, Asked: 3,
			Examples: []statsExample{exampleFor(relativeSentence(), "clause_relative")}},
		{Key: "passive_voice", Label: "被动语态", Count: 58, Writing: 2},
	}
	d.Tenses = []statsShare{{"一般现在时", 46}, {"现在完成时", 17}}
	d.Words = []statsWord{{Word: "ubiquitous", ZH: "无所不在的", Count: 4}}
	return d
}

// TestStatsViewShowsAPickedPoint draws the tab, and clicking a grammar point
// shows its examples in place of the first one's.
func TestStatsViewShowsAPickedPoint(t *testing.T) {
	a := newTestApp()
	a.tab = tabStats
	a.stats.data = sampleInsights()
	tt := ui.NewTester(a.view, 900, 700)
	for _, want := range []string{"238", "常遇到的语法", "定语从句", "问过 3 次", "写错 2 次", "你问过 3 次", "反复查的词", "ubiquitous", "时态"} {
		if !tt.HasText(want) {
			t.Fatalf("%q missing: %q", want, tt.Texts())
		}
	}
	if !strings.Contains(strings.Join(tt.Texts(), "\n"), "which were first proposed") {
		t.Fatalf("the first point's example is not shown: %q", tt.Texts())
	}
	if err := tt.Click("被动语态"); err != nil {
		t.Fatal(err)
	}
	if a.stats.pick != 1 {
		t.Fatalf("pick = %d after clicking the second point", a.stats.pick)
	}
	tt = ui.NewTester(a.view, 900, 700)
	if !tt.HasText("最近的句子里没有找到例句") {
		t.Fatalf("the second point's empty examples are not shown: %q", tt.Texts())
	}
}

// TestStatsViewEmpty tells a reader with nothing in the period so.
func TestStatsViewEmpty(t *testing.T) {
	a := newTestApp()
	a.tab = tabStats
	a.stats.data = &statsInsights{}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("这段时间还没有阅读") {
		t.Fatalf("texts %q", tt.Texts())
	}
	a.stats.data = nil
	tt = ui.NewTester(a.view, 900, 700)
	if !tt.HasText("正在统计…") {
		t.Fatalf("texts %q", tt.Texts())
	}
}
