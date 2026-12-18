package main

import (
	"strings"
	"testing"
	"time"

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
// selection had more than one, so the reader can tell them apart, and says
// what the sentence being written is waiting for.
func TestResultCardShowsSeveralSentences(t *testing.T) {
	a := textCardApp(t)
	next := &cardPart{s: Sentence{EN: "It takes time."}}
	a.card.Item.cards = append(a.card.Item.cards, next)
	a.card.Item.Status = "loading"
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	for _, want := range []string{"The goal is not to win but to learn.", "It takes time.", "翻译中…"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q: %q", want, tt.Texts())
		}
	}

	next.s.ZH = "这需要时间"
	tt.Frame()
	for _, want := range []string{"这需要时间", "分析语法…"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q once the Chinese is in: %q", want, tt.Texts())
		}
	}
}

// TestResultCardStreams checks the card while a sentence streams in: the
// selection stays until the Chinese starts, rather than a blank card while
// the model writes the English, and the grammar shows as it is written
// rather than all at once at the end.
func TestResultCardStreams(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	sel := "The goal is not to win but to learn."
	part := &cardPart{s: Sentence{EN: "The goal is not"}}
	it := &item{ID: 7, Kind: kindTranslation, Text: sel, Source: "selection", Status: "loading", inCard: true,
		cards: []*cardPart{part}}
	a.card = &resultCard{Sel: barSelection{Text: sel}, Item: it}
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if !tt.HasText(sel) || !tt.HasText("翻译中…") {
		t.Errorf("card while the English streams: %q", tt.Texts())
	}

	part.s.EN, part.s.ZH = sel, "目标不是赢，"
	tt.Frame()
	if !tt.HasText("目标不是赢，") || tt.HasText(sel) {
		t.Errorf("card once the Chinese starts: %q", tt.Texts())
	}

	part.s.ZH = "目标不是赢，而是学习。"
	part.s.Structure, part.s.Tense = "主系表", "一般现在时"
	part.s.Analysis.Chunks = []Chunk{{Role: "主语", EN: "The goal", ZH: "目标"}}
	tt.Frame()
	for _, want := range []string{"语法结构", "主系表", "分析语法…"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q while the grammar streams: %q", want, tt.Texts())
		}
	}
}

// TestStreamingIntoTheCardSparesTheMainWindow checks that a translation
// streaming into the card redraws the main window only a few times a second.
func TestStreamingIntoTheCardSparesTheMainWindow(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	start := time.Now()
	steps := []struct {
		after time.Duration
		due   bool
	}{
		{0, true},
		{10 * time.Millisecond, false},
		{mainStreamEvery - time.Millisecond, false},
		{mainStreamEvery, true},
		{mainStreamEvery + 50*time.Millisecond, false},
		{2 * mainStreamEvery, true},
	}
	for _, step := range steps {
		if got := a.mainRedrawDue(start.Add(step.after)); got != step.due {
			t.Errorf("redraw due %v in: %v, want %v", step.after, got, step.due)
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
	for _, want := range []string{"presence", "存在；出席", "播放发音", "在主窗口展开"} {
		if !tt.HasText(want) {
			t.Errorf("word card lacks %q: %q", want, tt.Texts())
		}
	}
	// The head has the word's own speaker, so the footer does not repeat it.
	if tt.HasText("复制译文") || tt.HasText("查询中…") || tt.HasText("朗读原文") {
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

// TestCardBounds checks where the card goes, under the selection's end or
// over it near the bottom of the screen, and that it keeps that side as it
// grows, without moving across the selection or off the work area.
func TestCardBounds(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1440, Height: 875}
	bottom := area.Y + area.Height - 4

	sel := barSelection{At: mygo.Point{X: 400, Y: 300}, HasPoint: true}
	var anchor cardAnchor
	small := cardBounds(sel, sel.At, cardTextW, 0, area, &anchor)
	top := 300 + barLineHalf + barClearance
	if small.X != 400+barOffsetX || small.Y != top || small.Height != cardStartH {
		t.Errorf("new card at %+v", small)
	}
	grown := cardBounds(sel, sel.At, cardTextW, 500, area, &anchor)
	if grown.Y != top || grown.Height != 500 {
		t.Errorf("grown card at %+v, want its top kept at %d", grown, top)
	}

	// Near the bottom it goes over the selection and grows upwards.
	sel.At = mygo.Point{X: 1300, Y: 800}
	anchor = cardAnchor{}
	small = cardBounds(sel, sel.At, cardTextW, 0, area, &anchor)
	edge := 800 - barLineHalf - barClearance
	if small.Y+small.Height != edge || small.X+cardTextW > 1440-4 {
		t.Errorf("card near the bottom at %+v, want it to end at %d", small, edge)
	}
	grown = cardBounds(sel, sel.At, cardTextW, 500, area, &anchor)
	if grown.Y+grown.Height != edge || grown.Height != 500 {
		t.Errorf("grown card near the bottom at %+v", grown)
	}

	// With room for the planned height under the selection but not for the
	// tallest card, it stays under it and stops at the edge of the screen.
	sel.At = mygo.Point{X: 400, Y: 520}
	anchor = cardAnchor{}
	cardBounds(sel, sel.At, cardTextW, 0, area, &anchor)
	tall := cardBounds(sel, sel.At, cardTextW, cardMaxH, area, &anchor)
	if tall.Y != 520+barLineHalf+barClearance || tall.Y+tall.Height != bottom {
		t.Errorf("tall card at %+v, want it under the selection down to %d", tall, bottom)
	}

	if h := cardHeight(2000, area); h != cardMaxH {
		t.Errorf("height = %d, want %d", h, cardMaxH)
	}
}

// TestResultCardFoldsTreeParts checks that the card's tree starts with its
// top-level parts folded, since the sentence above it shows every word: a
// part with children shows its role and meaning, and opens on a click.
func TestResultCardFoldsTreeParts(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if !tt.HasText("▶ 表语 不是赢而是学习") {
		t.Errorf("the 表语 part is not folded with its meaning: %q", tt.Texts())
	}
	if tt.HasText("(不定式) not to win 不是赢 ") {
		t.Errorf("a folded part shows its children: %q", tt.Texts())
	}
	if err := tt.Click("▶ 表语 不是赢而是学习"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("(不定式) not to win 不是赢 ") {
		t.Errorf("the part did not open: %q", tt.Texts())
	}

	// The main window's tree still starts open.
	a.items[0].Source = "paste"
	tm := ui.NewTester(a.view, 900, 700)
	if !tm.HasText("(不定式) but to learn 而是学习 ") {
		t.Errorf("the main window's tree is folded too: %q", tm.Texts())
	}
}

// TestResultCardButtonsFollowTheState checks that 复制译文 waits for the
// Chinese, and that a failed translation offers 重试, which asks again in the
// same card.
func TestResultCardButtonsFollowTheState(t *testing.T) {
	a := textCardApp(t)
	a.client, _ = newChatClient(a.cfg) // the retry asks a provider that is not set up
	it := a.card.Item
	it.cards, it.Status = nil, "loading"
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if tt.HasText("复制译文") || tt.HasText("重试") {
		t.Errorf("loading card: %q", tt.Texts())
	}

	it.Status, it.Err = "error", "请求超时"
	tt.Frame()
	if !tt.HasText("翻译失败：请求超时") || !tt.HasText("重试") || tt.HasText("复制译文") {
		t.Errorf("failed card: %q", tt.Texts())
	}
	if err := tt.Click("重试"); err != nil {
		t.Fatal(err)
	}
	card := a.currentCard()
	if card == nil || card.Item == it || card.Item.Text != it.Text || !card.Item.inCard {
		t.Fatalf("重试 did not ask again in the card: %+v", card)
	}
	a.cancelAll()
}

// TestResultCardSaysWhenMoreIsBelow checks the line under a body taller than
// the card shows.
func TestResultCardSaysWhenMoreIsBelow(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW, cardMaxH)
	if tt.HasText("下面还有内容") {
		t.Errorf("a short card says more is below: %q", tt.Texts())
	}
	s := cardTestSentence()
	s.Tip = strings.Repeat("这是一条很长的讲解。", 80)
	a.card.Item.cards[0].s = s
	tt.Frame()
	tt.Frame()
	if !tt.HasText("下面还有内容") {
		t.Errorf("a long card does not say more is below: %q", tt.Texts())
	}
}
