package main

import (
	"fmt"
	"log"
	"math"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// The result card is where the bar's 查词 and 翻译 show their answer: a panel
// beside the selection, as picked on the sample page, so the reader keeps
// reading where they were instead of the main window coming up over it. The
// item it shows is in the main window's list as well, and 在主窗口展开 brings
// that window up with it at the top, where it can be asked about.

// resultCard is what the card shows: the selection it answers and the item
// that holds the answer.
type resultCard struct {
	Sel  barSelection
	Item *item
	// Word is a lookup rather than a translation.
	Word bool
	// copied shows 已复制 on the copy button for a moment.
	copied bool
	// anchor is the side of the selection the card keeps as it grows, set
	// on the main thread the first time it is placed.
	anchor cardAnchor
}

const (
	// The card's size, in points: a word's card is narrower than a
	// sentence's. Its height follows what it shows, up to cardMaxH, with the
	// body scrolling past cardBodyMax.
	cardWordW   = 340
	cardTextW   = 460
	cardMaxH    = 600
	cardBodyMax = 450
	// cardStartH is the height the card opens at, before it has measured what
	// it shows.
	cardStartH = 120
	cardPad    = 16
	// cardCopiedFor is how long 已复制 shows.
	cardCopiedFor = 1200 * time.Millisecond
)

// openResultCard answers a selection from the bar in the card beside it: a
// word is looked up, anything else translated. The main window stays where it
// is.
func (a *app) openResultCard(sel barSelection, word bool) {
	var it *item
	if word {
		log.Printf("card: word %q from %s", sel.Text, sel.App)
		it = a.lookUpWordInCard(sel.Text, sel.App, sel.URL)
	} else {
		log.Printf("card: %d chars from %s", len(sel.Text), sel.App)
		it = a.enqueueInCard(sel.Text)
		a.noteSource(it, sel.App, sel.URL)
	}
	a.mu.Lock()
	a.card = &resultCard{Sel: sel, Item: it, Word: word}
	a.cardH = 0
	a.cardScroll = ui.ScrollState{}
	a.mu.Unlock()
	a.placeResultCard()
}

// currentCard is what the card shows, or nil.
func (a *app) currentCard() *resultCard {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.card
}

// closeResultCard takes the card away. The item stays in the main window's
// list.
func (a *app) closeResultCard() {
	a.mu.Lock()
	had := a.card != nil
	a.card = nil
	a.mu.Unlock()
	if w := a.cardWin.Load(); had && w != nil && !w.IsDestroyed() {
		w.Hide()
	}
}

// cardWidth is the card's width for what it shows.
func cardWidth(card *resultCard) int {
	if card.Word {
		return cardWordW
	}
	return cardTextW
}

// cardHeight is the card's height for what it measured, kept on the screen.
func cardHeight(measured int, area mygo.Rectangle) int {
	h := measured
	if h <= 0 {
		h = cardStartH
	}
	if h > cardMaxH {
		h = cardMaxH
	}
	if max := area.Height - 8; max > 0 && h > max {
		h = max
	}
	return h
}

// cardPlanH is the height the card plans for when it first picks a side of
// the selection: a translation grows well past cardStartH as it streams, and
// a side picked for the small card would have it jump across the selection
// once it grew.
const cardPlanH = 320

// cardAnchor is the edge of the card that stays put while it grows: its top,
// under the selection, or its bottom, over it. It is picked once for a card,
// so the card grows away from the selection instead of moving as the answer
// streams in.
type cardAnchor struct {
	set bool
	x   int
	// up has the card over the selection, its bottom at edge; otherwise its
	// top is at edge, under the selection.
	up   bool
	edge int
}

// cardBounds is where the card goes for a selection at a height it measured:
// where the bar was, at the bottom right of where the selection ends, under
// that line, or over it when there is no room under it for cardPlanH. The
// first call picks the side; later ones keep it and only grow the card, up to
// the edge of the work area, where its body scrolls.
func cardBounds(sel barSelection, at mygo.Point, w, measured int, area mygo.Rectangle, anchor *cardAnchor) mygo.Rectangle {
	top, bottom := area.Y+4, area.Y+area.Height-4
	if !anchor.set {
		plan := min(cardPlanH, bottom-top)
		x, below, above := barOrigin(sel, at, w, plan)
		anchor.set = true
		anchor.x = clampInt(x, area.X+4, area.X+area.Width-w-4)
		if below+plan <= bottom || above < top {
			anchor.up, anchor.edge = false, clampInt(below, top, bottom-plan)
		} else {
			anchor.up, anchor.edge = true, above+plan
		}
	}
	h := cardHeight(measured, area)
	if anchor.up {
		h = min(h, anchor.edge-top)
		return mygo.Rectangle{X: anchor.x, Y: anchor.edge - h, Width: w, Height: h}
	}
	h = min(h, bottom-anchor.edge)
	return mygo.Rectangle{X: anchor.x, Y: anchor.edge, Width: w, Height: h}
}

// placeResultCard shows the card beside the selection, making its panel the
// first time. It does nothing until the app runs.
func (a *app) placeResultCard() {
	if a.win == nil {
		return
	}
	mygo.App.WhenReady(func() {
		a.mu.Lock()
		card := a.card
		measured := a.cardH
		a.mu.Unlock()
		if card == nil {
			return // closed before it showed
		}
		at := card.Sel.At
		if !card.Sel.HasPoint {
			at = mygo.Screen.CursorScreenPoint()
		}
		area := mygo.Screen.DisplayNearestPoint(at).WorkArea
		w := cardWidth(card)
		b := cardBounds(card.Sel, at, w, measured, area, &card.anchor)
		x, y, h := b.X, b.Y, b.Height

		win := a.cardWin.Load()
		if win == nil || win.IsDestroyed() {
			win = mygo.NewWindow(mygo.WindowOptions{
				Title:           "TransReader 结果",
				Width:           w,
				Height:          h,
				X:               x,
				Y:               y,
				Hidden:          true,
				Panel:           true,
				AlwaysOnTop:     true,
				Frameless:       true,
				CornerRadius:    12,
				DisableResize:   true,
				DisableMinimize: true,
				DisableMaximize: true,
				BackgroundColor: "light-dark(#FAF9F7, #1C1B19)",
				Content:         ui.View(a.resultCardView),
			})
			win.OnClose(func(e *mygo.CloseEvent) {
				a.mu.Lock()
				quitting := a.quitting
				a.mu.Unlock()
				if quitting {
					return
				}
				e.PreventDefault()
				a.closeResultCard()
			})
			a.cardWin.Store(win)
		}
		// One move for size and place, and none when they are what the card
		// has: the card resizes with every line that streams in, and each
		// move is a native call on the main thread, where the card draws.
		if win.Bounds() != b {
			win.SetBounds(b)
		}
		if !win.IsVisible() {
			// Inactive, as the bar is: the app the text is in keeps the
			// keyboard and its selection.
			win.ShowInactive()
		}
		win.Invalidate()
	})
}

// fitResultCard sizes the card to the height its view measured, when that
// changed: the answer streams in, a section folds.
func (a *app) fitResultCard(h int) {
	a.mu.Lock()
	if a.card == nil || absInt(h-a.cardH) <= 1 {
		a.mu.Unlock()
		return
	}
	a.cardH = h
	a.mu.Unlock()
	if a.cardWin.Load() == nil {
		return
	}
	a.placeResultCard()
}

// pointerOnCard reports whether the pointer is over the card.
func (a *app) pointerOnCard() bool {
	win := a.cardWin.Load()
	if win == nil || win.IsDestroyed() || !win.IsVisible() {
		return false
	}
	p, ok := a.cursorPoint()
	if !ok {
		return false
	}
	b := win.Bounds()
	return p.X >= b.X && p.X < b.X+b.Width && p.Y >= b.Y && p.Y < b.Y+b.Height
}

// cardPressed is the mouse going down anywhere while the card shows: a press
// away from it closes it, as a press beside a popover does. It reports whether
// the press was on the card.
func (a *app) cardPressed() bool {
	if a.currentCard() == nil {
		return false
	}
	if a.pointerOnCard() {
		return true
	}
	a.closeResultCard()
	return false
}

// tickResultCard runs with each poll of the monitor: the card goes when
// another app comes to the front.
func (a *app) tickResultCard(front int) {
	card := a.currentCard()
	if card == nil {
		return
	}
	if front != 0 && card.Sel.PID != 0 && front != card.Sel.PID && front != os.Getpid() {
		a.closeResultCard()
	}
}

// resultCardView draws the card: a head with what it is and a close mark, the
// answer, and the actions under it.
func (a *app) resultCardView(c *ui.Context) {
	pal := paletteFor(a.dark(c))
	a.mu.Lock()
	card := a.card
	var copied bool
	if card != nil {
		copied = card.copied
	}
	a.mu.Unlock()

	// The tree's pieces explain themselves on a double click in the main
	// window; here they would explain whatever the main window drew last.
	a.drawItem, a.drawSentence = nil, nil

	ui.Column(c).Fill().Children(func() {
		if card == nil {
			return
		}
		inner := ui.Column(c).Shrink(0).Padding(14, cardPad, 12, cardPad)
		inner.Children(func() {
			if card.Word {
				a.cardWordBody(c, pal, card)
			} else {
				a.cardTextBody(c, pal, card)
			}
			a.cardFooter(c, pal, card, copied)
		})
		if b := inner.Bounds(); b.H > 0 {
			a.fitResultCard(int(math.Ceil(float64(b.H))))
		}
	})
}

// cardClose is the card's close mark.
func (a *app) cardClose(c *ui.Context, pal palette) {
	if iconButton(c, pal, iconX, "关闭", pal.muted) {
		a.closeResultCard()
	}
}

// cardWordBody is a looked-up word: the head the main window's card has, and
// its meanings scrolling under it.
func (a *app) cardWordBody(c *ui.Context, pal palette, card *resultCard) {
	it := card.Item
	s := wordPopSizes
	if it.Word == nil || it.Status == "loading" {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, card.Sel.Text).Font(fontSerif).FontSize(s.word).FontWeight(600).TextColor(pal.text)
			ui.Spacer(c)
			a.cardClose(c, pal)
		})
		ui.Row(c).AlignItems(ui.Center).Gap(8).Margin(10, 0, 4, 0).Children(func() {
			spinnerRing(c, pal)
			ui.Text(c, "查询中…").FontSize(12).TextColor(pal.muted)
		})
		return
	}
	w := it.Word
	if w.Error != "" {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, card.Sel.Text).Font(fontSerif).FontSize(s.word).FontWeight(600).TextColor(pal.text)
			ui.Spacer(c)
			a.cardClose(c, pal)
		})
		ui.Text(c, w.Error).FontSize(12).LineHeight(1.5).TextColor(pal.orange).Margin(8, 0, 0, 0).Selectable()
		return
	}
	ui.Row(c).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Children(func() {
			a.wordEntryHeader(c, pal, w, card.Sel.Text, s, 0)
		})
		a.cardClose(c, pal)
	})
	a.cardBody(c, pal, 6, func() {
		a.wordEntryBody(c, pal, w, s, true)
	})
}

// cardTextBody draws a translation as it streams: the selection, grey, until
// the first Chinese arrives, then each sentence's Chinese as it is written and
// its grammar a piece at a time after it.
func (a *app) cardTextBody(c *ui.Context, pal palette, card *resultCard) {
	it := card.Item
	a.mu.Lock()
	parts := snapshotParts(it.cards)
	status, errText := it.Status, it.Err
	grammarHidden := a.cfg.CardGrammarHidden
	a.mu.Unlock()

	// The model writes each sentence's English before its Chinese; showing
	// nothing while it does reads as a stall, so the card says what it waits
	// for.
	hasZH, writingZH := false, true
	for _, part := range parts {
		if part.s.ZH != "" {
			hasZH = true
		}
	}
	if n := len(parts); n > 0 && parts[n-1].s.ZH != "" && !parts[n-1].done {
		// The sentence being written has its Chinese; what streams now is
		// its grammar.
		writingZH = false
	}
	several := len(parts) > 1 || len(splitSourceSentences(card.Sel.Text)) > 1

	ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, "译文").FontSize(12).FontWeight(600).TextColor(pal.muted)
		if status == "loading" {
			label := "翻译中…"
			if !writingZH {
				label = "分析语法…"
			}
			spinnerRing(c, pal)
			ui.Text(c, label).FontSize(11).TextColor(pal.muted.Alpha(0.8))
		}
		ui.Spacer(c)
		a.cardClose(c, pal)
	})

	a.cardBody(c, pal, 8, func() {
		if !hasZH && status == "loading" && !several {
			ui.Text(c, card.Sel.Text).FontSize(12).LineHeight(1.6).TextColor(pal.muted.Alpha(0.7))
		}
		for i := range parts {
			a.cardSentence(c, pal, it, &parts[i], i, several, grammarHidden)
		}
		if status == "error" && errText != "" {
			ui.Column(c).Padding(8, 12).Radius(10).Margin(6, 0, 0, 0).
				Background(pal.orange.Alpha(0.08)).
				Children(func() {
					ui.Text(c, "翻译失败："+errText).FontSize(12).LineHeight(1.5).
						TextColor(pal.orange).Selectable()
				})
		}
	})
}

// snapshotParts copies the sentences the card draws, taken under a.mu: the
// one still streaming keeps changing on the translation's goroutine while the
// card draws it.
func snapshotParts(cards []*cardPart) []cardPart {
	out := make([]cardPart, len(cards))
	for i, part := range cards {
		out[i] = *part
		if !part.done {
			out[i].s.Analysis.Chunks = cloneChunks(part.s.Analysis.Chunks)
		}
	}
	return out
}

func cloneChunks(chunks []Chunk) []Chunk {
	if chunks == nil {
		return nil
	}
	out := make([]Chunk, len(chunks))
	for i, ch := range chunks {
		out[i] = ch
		out[i].Children = cloneChunks(ch.Children)
	}
	return out
}

// cardSentence draws one sentence: its English, grey, when the card shows
// several, its Chinese, and its grammar as far as it has been written.
func (a *app) cardSentence(c *ui.Context, pal palette, it *item, part *cardPart, index int, several, grammarHidden bool) {
	s := &part.s
	ui.Column(c).Margin(0, 0, 10, 0).Children(func() {
		if several && s.EN != "" {
			ui.Text(c, s.EN).FontSize(12).LineHeight(1.6).TextColor(pal.muted.Alpha(0.75)).Selectable()
		}
		if s.ZH != "" {
			ui.Text(c, s.ZH).FontSize(15).LineHeight(1.7).TextColor(pal.text).Selectable()
		}
		if len(s.Analysis.Chunks) == 0 && s.Structure == "" && strings.TrimSpace(s.Tip) == "" {
			return
		}
		a.cardGrammar(c, pal, it, s, index, grammarHidden)
	})
}

// cardGrammar is a sentence's grammar in the card: a line that folds it, the
// sentence with each part underlined in its role's colour, the structure and
// tense, the tree the main window draws, and the tip.
func (a *app) cardGrammar(c *ui.Context, pal palette, it *item, s *Sentence, index int, hidden bool) {
	head := ui.Row(c).AlignItems(ui.Center).Gap(6).Margin(10, 0, 0, 0).
		Padding(4, 0).Cursor(ui.CursorPointer)
	head.Children(func() {
		icon := iconChevronDown
		if hidden {
			icon = iconChevronRight
		}
		ui.Icon(c, icon).FontSize(10).TextColor(pal.muted)
		ui.Text(c, "语法结构").FontSize(12).FontWeight(600).TextColor(pal.muted)
		ui.Box(c).Height(1).Grow(1).Background(pal.border)
	})
	tip := "收起语法结构"
	if hidden {
		tip = "展开语法结构"
	}
	head.Label(tip).Tooltip(tip)
	if head.Clicked() {
		a.setCardGrammarHidden(!hidden)
		hidden = !hidden
	}
	if hidden {
		return
	}
	ui.Column(c).Margin(6, 0, 0, 0).Children(func() {
		if spans := roleUnderlined(pal, s.Analysis.Chunks); len(spans) > 0 {
			ui.RichText(c, spans...).LineHeight(1.9)
		}
		cardTags(c, pal, s)
		if len(s.Analysis.Chunks) > 0 {
			ui.Column(c).Margin(6, 0, 0, 0).Children(func() {
				a.treeFoldTop = true
				a.renderTree(c, pal, s.Analysis.Chunks, fmt.Sprintf("card-%d-%d", it.ID, index), 0)
				a.treeFoldTop = false
			})
		}
		cardTip(c, pal, s.Tip)
	})
}

// setCardGrammarHidden folds or opens the grammar in every card from now on,
// and keeps the choice.
func (a *app) setCardGrammarHidden(hidden bool) {
	a.mu.Lock()
	a.cfg.CardGrammarHidden = hidden
	a.mu.Unlock()
	go func() {
		if err := a.cfg.save(); err != nil {
			log.Printf("card: save config: %v", err)
		}
	}()
	if w := a.cardWin.Load(); w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
}

// roleUnderlined is the sentence again, each top-level part underlined in its
// role's colour, so its shape shows at a glance.
func roleUnderlined(pal palette, chunks []Chunk) []ui.Span {
	spans := make([]ui.Span, 0, 2*len(chunks))
	for _, ch := range chunks {
		text := chunkText(ch)
		if text == "" {
			continue
		}
		if len(spans) > 0 && !isPunctOnly(text) {
			spans = append(spans, ui.Span{Text: " ", Size: 14})
		}
		span := ui.Span{Text: text, Size: 14, Color: pal.text}
		if col, ok := pal.roleColor(ch.Role); ok {
			span.Underline = true
			span.DecorationColor = col
			span.DecorationThickness = 2
			span.UnderlineOffset = 3
		}
		spans = append(spans, span)
	}
	return spans
}

// chunkText is a chunk's English, or its children's when it has none of its
// own.
func chunkText(ch Chunk) string {
	if t := strings.TrimSpace(ch.EN); t != "" {
		return t
	}
	parts := make([]string, 0, len(ch.Children))
	for _, k := range ch.Children {
		if t := chunkText(k); t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, " ")
}

// cardFooter is what the card's answer can be taken on to.
func (a *app) cardFooter(c *ui.Context, pal palette, card *resultCard, copied bool) {
	ui.Row(c).AlignItems(ui.Center).Gap(6).Margin(10, 0, 0, 0).Children(func() {
		if a.cardFailed(card) && cardButton(c, pal, "重试", false) {
			a.retryResultCard(card)
		}
		if !card.Word && a.cardHasTranslation(card) {
			label := "复制译文"
			if copied {
				label = "已复制"
			}
			if cardButton(c, pal, label, false) {
				a.copyCardTranslation(c, card)
			}
		}
		// A word's head has its own speaker.
		if !card.Word && cardButton(c, pal, "朗读原文", false) {
			a.pronounce(wordResult{Word: card.Sel.Text})
		}
		ui.Spacer(c)
		label := "在主窗口展开"
		if !card.Word {
			label = "在主窗口展开，可问 AI"
		}
		if cardButton(c, pal, label, true) {
			a.closeResultCard()
			a.focusWindow()
		}
	})
}

// cardButton is one of the card's text buttons; the main one is filled.
func cardButton(c *ui.Context, pal palette, label string, main bool) bool {
	el := ui.Row(c).AlignItems(ui.Center).Padding(4, 10).Radius(6).Cursor(ui.CursorPointer)
	fg := pal.muted
	switch {
	case main:
		el.Background(pal.primary.Alpha(0.12))
		fg = pal.primary
		if el.Hovered() {
			el.Background(pal.primary.Alpha(0.2))
		}
	case el.Hovered():
		el.Background(pal.text.Alpha(0.06))
	}
	el.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(fg)
	})
	el.Label(label)
	return el.Clicked()
}

// copyCardTranslation copies the Chinese of the card's translation, and shows
// 已复制 for a moment.
func (a *app) copyCardTranslation(c *ui.Context, card *resultCard) {
	a.mu.Lock()
	var zh []string
	for _, part := range card.Item.cards {
		if t := strings.TrimSpace(part.s.ZH); t != "" {
			zh = append(zh, t)
		}
	}
	text := strings.Join(zh, "\n")
	if text != "" {
		card.copied = true
	}
	a.mu.Unlock()
	if text == "" {
		return
	}
	if a.monitor != nil {
		a.monitor.noteOwnCopy(text)
	}
	c.Services().WriteClipboard(text)
	time.AfterFunc(cardCopiedFor, func() {
		a.mu.Lock()
		card.copied = false
		a.mu.Unlock()
		if w := a.cardWin.Load(); w != nil && !w.IsDestroyed() {
			w.Invalidate()
		}
	})
}

// cardBody is the part of the card that scrolls. When more of it is below
// what shows, a line under it says so, and a click on it scrolls down.
func (a *app) cardBody(c *ui.Context, pal palette, top float32, children func()) {
	ui.Scroll(c).ScrollbarInsets(6, 2, 6, 0).MaxHeight(cardBodyMax).Margin(top, 0, 0, 0).
		TrackScroll(&a.cardScroll).Children(func() {
		ui.Column(c).Padding(0, scrollbarWidth, 0, 0).Children(children)
	})
	if a.cardScroll.MaxY <= 1 || a.cardScroll.Y >= a.cardScroll.MaxY-1 {
		return
	}
	more := ui.Row(c).AlignItems(ui.Center).Justify(ui.Center).Gap(4).Padding(3, 0).
		Radius(6).Cursor(ui.CursorPointer).BorderWidth(1, 0, 0, 0).BorderColor(pal.border)
	if more.Hovered() {
		more.Background(pal.text.Alpha(0.04))
	}
	more.Children(func() {
		ui.Icon(c, iconChevronDown).FontSize(9).TextColor(pal.muted)
		ui.Text(c, "下面还有内容").FontSize(11).TextColor(pal.muted)
	})
	more.Label("向下滚动")
	if more.Clicked() {
		a.cardScroll.ScrollTo(a.cardScroll.X, a.cardScroll.Y+cardBodyMax*0.8, ui.Smooth)
	}
}

// cardTags is the structure and tense of a sentence, set close to the
// sentence they describe.
func cardTags(c *ui.Context, pal palette, s *Sentence) {
	if s.Structure == "" && s.Tense == "" {
		return
	}
	ui.Row(c).Wrap().Gap(6).Margin(8, 0, 2, 0).Children(func() {
		if s.Structure != "" {
			ui.Text(c, s.Structure).FontSize(11).TextColor(pal.muted).
				Padding(2, 8).Radius(4).Background(pal.secondaryBtn)
		}
		if s.Tense != "" {
			ui.Text(c, s.Tense).FontSize(11).TextColor(pal.tense).
				Padding(2, 8).Radius(4).Background(pal.secondaryBtn)
		}
	})
}

// cardTip is the grammar tip on a light wash of the predicate's green, quieter
// than the sentence it explains.
func cardTip(c *ui.Context, pal palette, tip string) {
	if strings.TrimSpace(tip) == "" {
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Start).Margin(8, 0, 2, 0).
		Padding(7, 10).Radius(8).Background(pal.roleV.Alpha(0.08)).
		Children(func() {
			ui.Icon(c, iconInfoCircle).FontSize(12).TextColor(pal.roleV.Alpha(0.7)).Margin(2, 0, 0, 0)
			ui.Text(c, tip).FontSize(12).LineHeight(1.6).TextColor(pal.muted).Grow(1)
		})
}

// cardHasTranslation reports whether any of the card's Chinese has arrived.
func (a *app) cardHasTranslation(card *resultCard) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, part := range card.Item.cards {
		if strings.TrimSpace(part.s.ZH) != "" {
			return true
		}
	}
	return false
}

// cardFailed reports whether the card's translation or lookup failed.
func (a *app) cardFailed(card *resultCard) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return card.Item.Status == "error"
}

// retryResultCard asks again for what the card failed to get, in the same
// card.
func (a *app) retryResultCard(card *resultCard) {
	sel := card.Sel
	var it *item
	if card.Word {
		it = a.lookUpWordInCard(sel.Text, sel.App, sel.URL)
	} else {
		it = a.enqueueInCard(sel.Text)
		a.noteSource(it, sel.App, sel.URL)
	}
	a.mu.Lock()
	if a.card == card {
		a.card = &resultCard{Sel: sel, Item: it, Word: card.Word, anchor: card.anchor}
	}
	a.mu.Unlock()
	a.cardScroll = ui.ScrollState{}
	if w := a.cardWin.Load(); w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
}
