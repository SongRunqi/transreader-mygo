package main

import (
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	for _, want := range []string{
		"译文", "目标不是赢，而是学习。", "语法结构", "主系表", "一般现在时",
		"not…but 连接两个不定式。", "复制译文", "朗读原文", "在主窗口展开，可问 AI",
	} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q: %q", want, tt.Texts())
		}
	}
	// The English shows once, word by word above the Chinese, as the main
	// window has it: the grammar does not write it out again.
	if got := cardWordsText(tt); got != "The goal is not to win but to learn." {
		t.Errorf("the card's English reads %q: %q", got, tt.Texts())
	}
}

// cardWordsText is the English the card shows as words, joined: the texts
// from after the close mark up to the first Chinese.
func cardWordsText(tt *ui.Tester) string {
	var words []string
	on := false
	for _, s := range tt.Texts() {
		if s == "关闭" {
			on = true
			continue
		}
		if !on {
			continue
		}
		if strings.ContainsFunc(s, func(r rune) bool { return r >= 0x4e00 && r <= 0x9fff }) {
			break
		}
		words = append(words, s)
	}
	return strings.Join(words, " ")
}

// TestResultCardFoldsGrammar checks that the grammar folds, and stays folded
// for the next card.
func TestResultCardFoldsGrammar(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	for _, want := range []string{"It", "takes", "time.", "翻译中 · 第 2/2 句"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q: %q", want, tt.Texts())
		}
	}

	// The status says the same while the sentence's grammar streams as while
	// its Chinese does: it flipped between two labels.
	next.s.ZH = "这需要时间"
	tt.Frame()
	for _, want := range []string{"这需要时间", "翻译中 · 第 2/2 句"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q once the Chinese is in: %q", want, tt.Texts())
		}
	}
	if tt.HasText("分析语法…") {
		t.Errorf("the status changed its words: %q", tt.Texts())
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	if cardWordsText(tt) != sel || !tt.HasText("翻译中…") {
		t.Errorf("card while the English streams: %q", tt.Texts())
	}

	// The whole selection shows from the start, and stays when the Chinese
	// starts under it rather than being replaced by it.
	part.s.EN, part.s.ZH = sel, "目标不是赢，"
	tt.Frame()
	if !tt.HasText("目标不是赢，") || cardWordsText(tt) != sel {
		t.Errorf("card once the Chinese starts: %q", tt.Texts())
	}

	part.s.ZH = "目标不是赢，而是学习。"
	part.s.Structure, part.s.Tense = "主系表", "一般现在时"
	part.s.Analysis.Chunks = []Chunk{{Role: "主语", EN: "The goal", ZH: "目标"}}
	tt.Frame()
	for _, want := range []string{"语法结构", "主系表", "翻译中…"} {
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
	tt := ui.NewTester(a.resultCardView, cardWordW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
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
	a := newApp(config.Load())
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	// The role, then its toggle, then its meaning, each an element of the
	// header row so they centre on one line.
	for _, want := range []string{"展开表语", "表语", "▶", "不是赢而是学习"} {
		if !tt.HasText(want) {
			t.Errorf("the 表语 part is not folded with its meaning (%q missing): %q", want, tt.Texts())
		}
	}
	if tt.HasText("not to win 不是赢") {
		t.Errorf("a folded part shows its children: %q", tt.Texts())
	}
	if err := tt.Click("展开表语"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("not to win 不是赢") || !tt.HasText("(不定式)") || !tt.HasText("▼") {
		t.Errorf("the part did not open: %q", tt.Texts())
	}

	// The main window's tree still starts open.
	a.items[0].Source = "paste"
	tm := ui.NewTester(a.view, 900, 700)
	if !tm.HasText("but to learn 而是学习") {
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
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
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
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

// TestResultCardKeepsItsHeightAsItScrolls checks that a card whose body
// scrolls keeps its height all the way down: the line saying more is below
// went once the end showed, and the card shrank, then grew back as it
// scrolled up again.
func TestResultCardKeepsItsHeightAsItScrolls(t *testing.T) {
	a := textCardApp(t)
	s := cardTestSentence()
	s.Tip = strings.Repeat("这是一条很长的讲解。", 80)
	a.card.Item.cards[0].s = s
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	settle := func() {
		for i := 0; i < 4; i++ {
			tt.Frame()
			tt.Advance(50 * time.Millisecond)
		}
	}
	settle()
	if a.cardScroll.MaxY <= 1 {
		t.Fatalf("the long card does not scroll: MaxY %v", a.cardScroll.MaxY)
	}
	top := a.cardH

	a.cardScroll.Y = a.cardScroll.MaxY
	settle()
	if a.cardH != top {
		t.Errorf("the card is %d tall scrolled to the end, %d at the top", a.cardH, top)
	}
	if _, ok := tt.Find("向下滚动"); ok {
		t.Error("the line still offers to scroll down at the end")
	}

	a.cardScroll.Y = 0
	settle()
	if a.cardH != top {
		t.Errorf("the card is %d tall scrolled back up, %d before", a.cardH, top)
	}
}

// TestResultCardTreeOpensWhenSet checks the setting that opens the card's
// tree: its top-level parts show their children from the start, while the
// sentence streams as once it is done.
func TestResultCardTreeOpensWhenSet(t *testing.T) {
	a := textCardApp(t)
	a.cfg.CardTreeExpanded = true
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	if !tt.HasText("not to win 不是赢") {
		t.Errorf("the tree is folded with the setting on: %q", tt.Texts())
	}

	part := a.card.Item.cards[0]
	part.done = false
	a.card.Item.Status = "loading"
	tt.Frame()
	if !tt.HasText("not to win 不是赢") {
		t.Errorf("the tree is folded while it streams: %q", tt.Texts())
	}
}

// TestResultCardListsEverySentenceFirst checks the card before the model has
// written anything: every sentence of the selection shows, with which one is
// being translated, rather than the selection's text greyed out until the
// first Chinese replaces it.
func TestResultCardListsEverySentenceFirst(t *testing.T) {
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	a := newTestApp()
	sel := "Reading slowly helps. It takes time."
	it := &item{ID: 9, Kind: kindTranslation, Text: sel, Source: "selection", Status: "loading", inCard: true}
	a.card = &resultCard{Sel: barSelection{Text: sel}, Item: it}
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	for _, want := range []string{"Reading", "helps.", "It", "time.", "翻译中 · 第 1/2 句"} {
		if !tt.HasText(want) {
			t.Errorf("card lacks %q before any answer: %q", want, tt.Texts())
		}
	}
	if got := cardSourceSentences(sel); len(got) != 2 || got[0] != "Reading slowly helps." {
		t.Errorf("sentences = %q", got)
	}
}

// TestResultCardRefitsWithoutThePointer checks that the card takes its new
// height as soon as its content changes, with nothing else happening: a
// failed translation's message was cut off until the pointer moved over the
// card, as the height it measured showed only in the frame after.
func TestResultCardRefitsWithoutThePointer(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	tt.Frame()
	open := a.cardH

	// Folding the grammar changes nothing but the content: no animation
	// asks for frames that would hide a missing one.
	a.cfg.CardGrammarHidden = true
	tt.Frame()
	if a.cardH >= open {
		t.Fatalf("card height %d after folding, %d open", a.cardH, open)
	}
	if tt.FramePending() {
		t.Error("the card keeps asking for frames once it fits")
	}

	it := a.card.Item
	it.Status, it.Err = "error", connDroppedMsg
	before := a.cardH
	tt.Frame()
	tt.Advance(time.Second)
	if a.cardH <= before {
		t.Errorf("card height %d after the error, %d before", a.cardH, before)
	}
	if !tt.HasText(connDroppedMsg) || tt.HasText("翻译失败："+connDroppedMsg) {
		t.Errorf("the dropped connection's words: %q", tt.Texts())
	}
}

// TestResultCardWordsLookUpAndPick checks the card's English: a click on a
// word looks it up under the sentence, and a pick of several shows the bar
// of what to do with it there, in the card and not in the main window.
func TestResultCardWordsLookUpAndPick(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	if err := tt.Click("goal"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	pop := a.wordPop
	a.mu.Unlock()
	if pop == nil || !pop.Card || pop.Word != "goal" || pop.Sentence != 0 {
		t.Fatalf("a click on a word looked up %+v", pop)
	}
	// The lookup's own answer (no API key here) may come before or after
	// this one: a copy of the popup, which it no longer answers, holds it.
	a.mu.Lock()
	answered := *pop
	answered.Loading, answered.Err = false, ""
	answered.Result = &wordResult{Word: "goal", Meanings: []wordMeaning{{Pos: "n.", ZH: "目标；球门"}}}
	a.wordPop = &answered
	a.mu.Unlock()
	tt.Frame()
	for _, want := range []string{"目标；球门", "n."} {
		if !tt.HasText(want) {
			t.Errorf("the lookup lacks %q: %q", want, tt.Texts())
		}
	}
	// The main window lists the same sentence and leaves the card's word
	// alone.
	a.items[0].Source = "paste"
	tm := ui.NewTester(a.view, 900, 700)
	if tm.HasText("目标；球门") {
		t.Errorf("the main window shows the card's lookup: %q", tm.Texts())
	}

	a.drawingCard = true
	a.selectPhrase(a.card.Item, &a.card.Item.cards[0].s, 0, 1, 3, "goal is not")
	a.drawingCard = false
	tt.Frame()
	for _, want := range []string{"「goal is not」", "解释", "复制", "朗读"} {
		if !tt.HasText(want) {
			t.Errorf("the pick's bar lacks %q: %q", want, tt.Texts())
		}
	}
	if a.wordPop != nil {
		t.Error("the lookup stayed open under a pick")
	}
	tm.Frame()
	if tm.HasText("「goal is not」") {
		t.Errorf("the main window shows the card's pick: %q", tm.Texts())
	}

	a.closeResultCard()
	if a.currentSelection() != nil {
		t.Error("the card's pick outlived the card")
	}
}

// TestCardPanelKeepsItsSize checks that the card's panel is placed once for
// the tallest card on its side of the selection, and does not move or resize
// as the card grows in it: each native resize showed the last frame
// stretched for a moment, so a card growing line by line flickered. The card
// and the part of the panel that takes the pointer follow its height.
func TestCardPanelKeepsItsSize(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1440, Height: 875}
	for _, at := range []mygo.Point{{X: 400, Y: 300}, {X: 1300, Y: 800}} {
		sel := barSelection{At: at, HasPoint: true}
		var anchor cardAnchor
		panel, shown, _ := cardPanel(sel, at, cardTextW, 0, area, &anchor)
		for _, h := range []int{180, 320, 500, cardMaxH} {
			p, s, r := cardPanel(sel, at, cardTextW, h, area, &anchor)
			if p != panel {
				t.Errorf("at %v the panel moved from %+v to %+v as the card grew to %d", at, panel, p, h)
			}
			if s.Height < shown.Height {
				t.Errorf("at %v the card shrank to %+v growing to %d", at, s, h)
			}
			if r.Width != s.Width || r.Height != s.Height || r.X != s.X-p.X || r.Y != s.Y-p.Y {
				t.Errorf("at %v the region %+v is not the card %+v in the panel %+v", at, r, s, p)
			}
			if s.Y < p.Y+cardShadowPad || s.Y+s.Height > p.Y+p.Height-cardShadowPad {
				t.Errorf("at %v the card %+v is outside its panel %+v", at, s, p)
			}
			if anchor.up && s.Y+s.Height != p.Y+p.Height-cardShadowPad {
				t.Errorf("at %v the card over the selection %+v is not at the bottom of its panel %+v", at, s, p)
			}
			if !anchor.up && s.Y != p.Y+cardShadowPad {
				t.Errorf("at %v the card under the selection %+v is not at the top of its panel %+v", at, s, p)
			}
			shown = s
		}
	}
}

// TestResultCardFitsLittleRoom checks a card with less room on its side of
// the selection than it needs, as near the edge of the screen: its body
// scrolls in what is left, and its buttons stay in the card, rather than
// the card cutting them off with the end of the body.
func TestResultCardFitsLittleRoom(t *testing.T) {
	a := textCardApp(t)
	s := cardTestSentence()
	s.Tip = strings.Repeat("这是一条很长的讲解。", 80)
	a.card.Item.cards[0].s = s
	const room = 300
	a.cardRoom = room
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	for i := 0; i < 6; i++ {
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
	}
	if a.cardH > room {
		t.Errorf("the card measures %d with %d of room", a.cardH, room)
	}
	r, ok := tt.Find("在主窗口展开，可问 AI")
	if !ok {
		t.Fatalf("no button to open the main window: %q", tt.Texts())
	}
	if bottom := r.Y + r.H; bottom > cardShadowPad+room {
		t.Errorf("the button ends at %v, past the card's %d", bottom, cardShadowPad+room)
	}
	if a.cardScroll.MaxY <= 1 {
		t.Error("the body does not scroll in the room left")
	}
}

// TestCardBodyLimit checks the height the card's body may take: all of
// cardBodyMax with room, what is left beside the rest of the card with
// less, and never less than cardBodyMin.
func TestCardBodyLimit(t *testing.T) {
	for _, tc := range []struct {
		room, chrome int
		want         float32
	}{
		{0, 0, cardBodyMax},
		{cardMaxH, 120, cardBodyMax},
		{300, 120, 178},
		{150, 120, cardBodyMin},
	} {
		if got := cardBodyLimit(tc.room, tc.chrome); got != tc.want {
			t.Errorf("cardBodyLimit(%d, %d) = %v, want %v", tc.room, tc.chrome, got, tc.want)
		}
	}
}

// TestCardRevealWaitIsForItsOwnCard checks that the wait to show a card
// placed unseen does not show a card placed after it, before that card has
// drawn.
func TestCardRevealWaitIsForItsOwnCard(t *testing.T) {
	a := newTestApp()
	a.cardReveal, a.cardRevealGen = cardRevealFrames, 2
	a.revealResultCardNow(nil, 1)
	if a.cardReveal != cardRevealFrames {
		t.Errorf("the first card's wait showed the second: %d frames left", a.cardReveal)
	}
}

// TestResultCardPanelIsClear checks that the card's panel shows nothing
// around the card: the root painted the theme's background there, a white
// panel around the card on the screen.
func TestResultCardPanelIsClear(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	tt.Frame()
	img := tt.Image()
	b := img.Bounds()
	for _, p := range [][2]int{{b.Min.X + 1, b.Min.Y + 1}, {b.Max.X - 2, b.Max.Y - 2}} {
		if c := img.RGBAAt(p[0], p[1]); c.A != 0 {
			t.Errorf("the panel paints %v at %v, outside the card", c, p)
		}
	}
	// The card itself is painted.
	mid := img.RGBAAt(b.Min.X+b.Dx()/2, b.Min.Y+cardShadowPad+20)
	if mid.A == 0 {
		t.Error("the card is not painted")
	}
}

// TestResultCardTreeRowsShareOneLine checks a folded part's header: the role,
// then its toggle right after it, then its meaning, centred on one line, and
// that nothing washes a part's row under the pointer.
func TestResultCardTreeRowsShareOneLine(t *testing.T) {
	a := textCardApp(t)
	tt := ui.NewTester(a.resultCardView, cardTextW+2*cardShadowPad, cardMaxH+2*cardShadowPad)
	role, ok1 := tt.Find("表语")
	arrow, ok2 := tt.Find("▶")
	zh, ok3 := tt.Find("不是赢而是学习")
	if !ok1 || !ok2 || !ok3 {
		t.Fatalf("the folded header is missing a piece: %q", tt.Texts())
	}
	if !(role.X < arrow.X && arrow.X < zh.X) {
		t.Errorf("the toggle is not between the role and its meaning: role %v, toggle %v, meaning %v", role, arrow, zh)
	}
	mid := func(r ui.Rect) float32 { return r.Y + r.H/2 }
	for name, r := range map[string]ui.Rect{"toggle": arrow, "meaning": zh} {
		if d := mid(r) - mid(role); d > 1 || d < -1 {
			t.Errorf("the %s is %.1f off the role's centre line", name, d)
		}
	}
	if role.H != zh.H {
		t.Errorf("the role is %.1f tall and its meaning %.1f: they should share a line height", role.H, zh.H)
	}

	before := tt.Image()
	scale := float32(before.Bounds().Dx()) / float32(cardTextW+2*cardShadowPad)
	px := func(img *image.RGBA, x, y float32) color.RGBA {
		return img.RGBAAt(int(x*scale), int(y*scale))
	}
	probeX, probeY := zh.X+zh.W+20, mid(zh)
	was := px(before, probeX, probeY)
	tt.Move(probeX, probeY)
	tt.Frame()
	if now := px(tt.Image(), probeX, probeY); now != was {
		t.Errorf("the row is washed under the pointer: %v became %v", was, now)
	}
}

// TestTreeGlossIsReadable checks the weight and strength of a part's Chinese.
func TestTreeGlossIsReadable(t *testing.T) {
	pal := paletteFor(false)
	spans := textSpans(pal, Chunk{Role: "主语", EN: "The goal", ZH: "目标"}, 0, "")
	zh := spans[len(spans)-1]
	if zh.Text != "目标" || zh.Weight != 500 || zh.Color != pal.muted.Alpha(0.74) {
		t.Errorf("the Chinese is %+v", zh)
	}
}
