package main

import (
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// cardSentence is a finished sentence with its grammar, as a translation
// leaves it.
func cardTestSentence() Sentence {
	s := Sentence{
		EN: "The goal is not to win but to learn.", ZH: "目标不是赢，而是学习。",
		Structure: "主系表", Tense: "一般现在时", Tip: "not…but 连接两个不定式。",
	}
	s.Analysis.Chunks = []Chunk{
		{Role: "主语", EN: "The goal", ZH: "目标"},
		{Role: "系动词", EN: "is", ZH: "是"},
		{Role: "表语", ZH: "不是赢而是学习", Children: []Chunk{
			{Role: "不定式", EN: "not to win", ZH: "不是赢"},
			{Role: "不定式", EN: "but to learn", ZH: "而是学习"},
		}},
		{EN: "."},
	}
	return s
}

// textCardApp is an app whose card shows a finished translation.
func textCardApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	it := &item{
		ID: 42, Text: "The goal is not to win but to learn.", Source: "selection",
		Status: "done", inCard: true,
		cards: []*cardPart{{done: true, s: cardTestSentence()}},
	}
	a.items = []*item{it}
	a.card = &resultCard{
		Sel:  barSelection{Text: it.Text, App: "Safari", PID: 7},
		Item: it,
	}
	return a
}

// TestResultCardShowsTranslationAndGrammar checks the sentence card as the
// sample page has it: the Chinese, the grammar under it, and the actions.
func TestResultCardShowsTranslationAndGrammar(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	for _, want := range []string{
		"译文", "目标不是赢，而是学习。", "语法结构", "主系表", "一般现在时",
		"not…but 连接两个不定式。", "复制译文", "朗读原文", "在主窗口展开，可问 AI",
	} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q: %q", want, tt.Texts())
		}
	}
	// One sentence: its English is what the reader selected, so it shows
	// only once, underlined in the grammar, and not again above the Chinese.
	n := 0
	for _, s := range tt.Texts() {
		if s == "The goal is not to win but to learn." {
			n++
		}
	}
	if n != 1 {
		t.Errorf("the selected sentence shows %d times: %q", n, tt.Texts())
	}
}

// TestResultCardFoldsGrammar checks that the grammar folds, and stays folded
// for the next card.
func TestResultCardFoldsGrammar(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if err := tt.Click("语法结构"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("主系表") || tt.HasText("not…but 连接两个不定式。") {
		t.Errorf("grammar still shows after folding: %q", tt.Texts())
	}
	if !tt.HasText("目标不是赢，而是学习。") {
		t.Errorf("the translation went with the grammar: %q", tt.Texts())
	}
	if !a.cfg.CardGrammarHidden {
		t.Error("the fold was not kept in the settings")
	}

	b := textCardApp(t)
	b.cfg.CardGrammarHidden = true
	tb := ui.NewTester(b.resultCardView, cardTextW, cardMaxH)
	if tb.HasText("主系表") || !tb.HasText("语法结构") {
		t.Errorf("a new card ignores the fold: %q", tb.Texts())
	}
}

// TestResultCardCopiesTranslation checks 复制译文.
func TestResultCardCopiesTranslation(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if err := tt.Click("复制译文"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got := tt.Clipboard(); got != "目标不是赢，而是学习。" {
		t.Errorf("clipboard = %q", got)
	}
	if !tt.HasText("已复制") {
		t.Errorf("no 已复制 after copying: %q", tt.Texts())
	}
}

// TestResultCardShowsSeveralSentences shows each sentence's English when the
// selection had more than one, so the reader can tell them apart.
func TestResultCardShowsSeveralSentences(t *testing.T) {
	a := textCardApp(t)
	a.card.Item.cards = append(a.card.Item.cards, &cardPart{s: Sentence{EN: "It takes time.", ZH: "这需要时间"}})
	a.card.Item.Status = "loading"
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	for _, want := range []string{"The goal is not to win but to learn.", "It takes time.", "这需要时间", "翻译中…"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q: %q", want, tt.Texts())
		}
	}
}

// TestResultCardShowsWord checks the word card: the word, its meaning, and no
// 复制译文.
func TestResultCardShowsWord(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	it := &item{ID: 9, Kind: kindWord, Text: "presence", Source: "selection", Status: "loading", inCard: true}
	a.items = []*item{it}
	a.card = &resultCard{Sel: barSelection{Text: "presence", PID: 7}, Item: it, Word: true}
	tt := ui.NewTester(a.resultCardView, cardWordW, cardMaxH)
	if !tt.HasText("presence") || !tt.HasText("查询中…") {
		t.Errorf("loading card: %q", tt.Texts())
	}

	a.mu.Lock()
	it.Word = &wordResult{Word: "presence", Phonetic: "/ˈprezəns/", Meanings: []wordMeaning{
		{Pos: "n.", ZH: "存在；出席", Senses: []wordSense{{Definition: "the state of being present"}}},
	}}
	it.Status = "done"
	a.mu.Unlock()
	tt.Frame()
	for _, want := range []string{"presence", "存在；出席", "朗读原文", "在主窗口展开"} {
		if !tt.HasText(want) {
			t.Errorf("word card lacks %q: %q", want, tt.Texts())
		}
	}
	if tt.HasText("复制译文") || tt.HasText("查询中…") {
		t.Errorf("word card: %q", tt.Texts())
	}
}

// TestBarOpensResultCard checks that the bar's 查词 answers in the card,
// leaving the main window alone, and that the bar goes.
func TestBarOpensResultCard(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newApp(loadConfig())
	a.offerSelection(barSelection{Text: "presence", App: "Safari", PID: 7})
	sel := *a.currentBar()
	tt := ui.NewTester(a.floatBarView, barWidth(sel), barHeight)
	if err := tt.Click("查词"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	card := a.currentCard()
	if card == nil || !card.Word || card.Sel.Text != "presence" {
		t.Fatalf("card = %+v", card)
	}
	if card.Item == nil || !card.Item.inCard || card.Item.Kind != kindWord {
		t.Errorf("card item = %+v", card.Item)
	}
	if a.currentBar() != nil {
		t.Error("the bar stayed after 查词")
	}
}

// TestResultCardCloses checks the ways the card goes: a press away from it,
// another app coming to the front, and its close mark.
func TestResultCardCloses(t *testing.T) {
	a := textCardApp(t)
	if a.barPressed() {
		t.Error("a press away from the card counted as on it")
	}
	if a.currentCard() != nil {
		t.Error("the card stayed after a press away from it")
	}

	a = textCardApp(t)
	a.tickResultCard(7)
	if a.currentCard() == nil {
		t.Error("the card went while its app was still in front")
	}
	a.tickResultCard(99)
	if a.currentCard() != nil {
		t.Error("the card stayed when another app came to the front")
	}

	a = textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if err := tt.Click("关闭"); err != nil {
		t.Fatal(err)
	}
	if a.currentCard() != nil {
		t.Error("the card stayed after its close mark")
	}
}

// TestRoleUnderlined checks the underlined sentence: a space between parts,
// none before punctuation, and a part with no English of its own spelled out
// from its children.
func TestRoleUnderlined(t *testing.T) {
	pal := paletteFor(false)
	var got string
	for _, s := range roleUnderlined(pal, cardTestSentence().Analysis.Chunks) {
		got += s.Text
	}
	if want := "The goal is not to win but to learn."; got != want {
		t.Errorf("underlined sentence = %q, want %q", got, want)
	}
}

// TestCardOrigin checks where the card goes: under the selection's end, or
// over it near the bottom of the screen, and inside the work area.
func TestCardOrigin(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1440, Height: 875}
	sel := barSelection{At: mygo.Point{X: 400, Y: 300}, HasPoint: true}
	x, y := cardOrigin(sel, sel.At, cardTextW, 300, area)
	if x != 400+barOffsetX || y != 300+barLineHalf+barClearance {
		t.Errorf("card at %d,%d", x, y)
	}
	sel.At = mygo.Point{X: 1300, Y: 800}
	x, y = cardOrigin(sel, sel.At, cardTextW, 300, area)
	if y+300 > 800-barLineHalf || x+cardTextW > 1440-4 {
		t.Errorf("card at %d,%d runs over the selection or off the screen", x, y)
	}
	if h := cardHeight(2000, area); h != cardMaxH {
		t.Errorf("height = %d, want %d", h, cardMaxH)
	}
}
