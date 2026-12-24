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
	// cardShadowPad is the room around the card, inside its panel, for the
	// shadow it draws.
	cardShadowPad = 20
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
		it = a.enqueueInCard(sel.Text, sel.source())
		a.noteSource(it, sel.App, sel.URL)
	}
	a.mu.Lock()
	a.card = &resultCard{Sel: sel, Item: it, Word: word}
	a.cardH = 0
	if !word {
		a.cardH = cardEstimateH(sel.Text)
	}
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
	a.dropCardPicksLocked()
	a.mu.Unlock()
	if w := a.cardWin.Load(); had && w != nil && !w.IsDestroyed() {
		// No region while hidden: the pointer is no longer watched.
		w.SetInputRegion(nil)
		w.Hide()
	}
}

// dropCardPicksLocked lets go of what the card's words held: a pick, a
// looked-up word, a question. They go with the card.
func (a *app) dropCardPicksLocked() {
	if a.selection != nil && a.selection.Card {
		a.selection = nil
	}
	if a.wordPop != nil && a.wordPop.Card {
		a.wordPop = nil
	}
	if a.explain != nil && a.explain.Card {
		a.explain = nil
	}
	if a.wordDrag.card {
		a.wordDrag = wordDrag{}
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

// cardPanel is where the card's panel goes and what of it shows: the panel
// as tall as the card can grow on its side of the selection, with room
// around it for the card's shadow; the card at the height it measured; and
// the card's place in the panel, which alone takes the pointer. The panel
// does not change as the card grows; the card and its place do.
func cardPanel(sel barSelection, at mygo.Point, w, measured int, area mygo.Rectangle, anchor *cardAnchor) (panel, shown, region mygo.Rectangle) {
	full := cardBounds(sel, at, w, cardMaxH, area, anchor)
	shown = cardBounds(sel, at, w, measured, area, anchor)
	panel = mygo.Rectangle{
		X:      full.X - cardShadowPad,
		Y:      full.Y - cardShadowPad,
		Width:  full.Width + 2*cardShadowPad,
		Height: full.Height + 2*cardShadowPad,
	}
	region = mygo.Rectangle{X: shown.X - panel.X, Y: shown.Y - panel.Y, Width: shown.Width, Height: shown.Height}
	return panel, shown, region
}

// placeResultCard shows the card beside the selection, making its panel the
// first time. It does nothing until the app runs.
//
// The panel is as tall as the card can grow on its side of the selection,
// and transparent: the card is drawn in it at the height it measured, and
// grows inside it as the answer streams in. The panel itself is not resized
// as the card grows: each native resize showed the last frame stretched to
// the new size until the next frame of that size drew (the GPU layer scales
// its contents to the window), so a card resized with every line flickered
// as it expanded. Only the card takes the pointer; the rest of the panel
// lets it through to the app under it.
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
		b, shown, place := cardPanel(card.Sel, at, w, measured, area, &card.anchor)
		region := []mygo.Rectangle{place}
		room := b.Height - 2*cardShadowPad
		a.mu.Lock()
		if a.card != card {
			a.mu.Unlock()
			return // another card took its place
		}
		changed := a.cardRect != shown || a.cardRoom != room || a.cardUp != card.anchor.up
		a.cardRoom, a.cardUp, a.cardRect = room, card.anchor.up, shown
		a.mu.Unlock()

		win := a.cardWin.Load()
		if win == nil || win.IsDestroyed() {
			win = mygo.NewWindow(mygo.WindowOptions{
				Title:           "TransReader 结果",
				Width:           b.Width,
				Height:          b.Height,
				X:               b.X,
				Y:               b.Y,
				Hidden:          true,
				Panel:           true,
				AlwaysOnTop:     true,
				Frameless:       true,
				Transparent:     true,
				DisableShadow:   true,
				DisableResize:   true,
				DisableMinimize: true,
				DisableMaximize: true,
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
			// No system frame around the panel, which is far larger than
			// the card: only the card's own border and shadow show.
			plainPanel(win)
			a.cardWin.Store(win)
			changed = true
		}
		visible := win.IsVisible()
		moved := win.Bounds() != b
		if !visible || moved {
			// Unseen until it drew this card (revealResultCard): shown
			// again, the panel would show the frame it hid with, the last
			// card's, before this one's; moved while it shows, as a card
			// at the pointer replacing the one showing, it would show the
			// last card's frame stretched to its new place.
			win.SetOpacity(0)
			a.mu.Lock()
			a.cardReveal = cardRevealFrames
			a.cardRevealGen++
			gen := a.cardRevealGen
			a.mu.Unlock()
			time.AfterFunc(cardRevealWait, func() { a.revealResultCardNow(win, gen) })
		}
		// The panel moves and resizes only for a new card, which may go
		// elsewhere and be wider or narrower: as the card grows, only the
		// part of the panel that takes the pointer does.
		if moved {
			win.SetBounds(b)
		}
		if changed || !visible {
			win.SetInputRegion(region)
		}
		if !visible {
			// Inactive, as the bar is: the app the text is in keeps the
			// keyboard and its selection.
			win.ShowInactive()
		}
		win.Invalidate()
	})
}

const (
	// cardRevealFrames is how many frames of a new card draw before its
	// panel shows: the first is presented by the time the second draws.
	cardRevealFrames = 2
	// cardRevealWait shows the panel anyway if its frames are slow to come.
	cardRevealWait = 250 * time.Millisecond
)

// revealResultCard runs as the card draws a frame of what it shows: once
// cardRevealFrames have drawn since its panel came up, the panel shows.
func (a *app) revealResultCard(c *ui.Context) {
	a.mu.Lock()
	if a.cardReveal <= 0 {
		a.mu.Unlock()
		return
	}
	a.cardReveal--
	done := a.cardReveal == 0
	a.mu.Unlock()
	if !done {
		c.Invalidate()
		return
	}
	if w := a.cardWin.Load(); w != nil && !w.IsDestroyed() {
		w.SetOpacity(1)
	}
}

// revealResultCardNow shows the card's panel if it is still unseen since
// the placing gen: a later card placed since waits for its own frames.
func (a *app) revealResultCardNow(win *mygo.Window, gen int) {
	a.mu.Lock()
	pending := a.cardReveal > 0 && a.cardRevealGen == gen
	if pending {
		a.cardReveal = 0
	}
	a.mu.Unlock()
	if pending && !win.IsDestroyed() {
		win.SetOpacity(1)
	}
}

// fitResultCard keeps the height the card's view measured, when that
// changed: the answer streams in, a section folds. The card draws at that
// height in its panel, and the part of the panel that takes the pointer
// follows it.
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

// pointerOnCard reports whether the pointer is over the card: the card
// itself, not the transparent rest of its panel.
func (a *app) pointerOnCard() bool {
	win := a.cardWin.Load()
	if win == nil || win.IsDestroyed() || !win.IsVisible() {
		return false
	}
	p, ok := a.cursorPoint()
	if !ok {
		return false
	}
	a.mu.Lock()
	b := a.cardRect
	a.mu.Unlock()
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

// tickResultCard runs with the pointer watch while the card shows: the card
// goes when another app comes to the front.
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
	room, up := a.cardRoom, a.cardUp
	a.mu.Unlock()
	a.cardFrameRoom, a.cardBodyH = room, 0

	// The tree's pieces explain themselves on a double click in the main
	// window; here they would explain whatever the main window drew last.
	a.drawItem, a.drawSentence = nil, nil
	a.drawingCard = true
	defer func() { a.drawingCard = false }()

	// The panel is transparent, and as tall as the card can grow: the card
	// is drawn in it, under the selection from the panel's top or over it
	// from its bottom, so that it grows away from the selection. The view's
	// root paints the theme's background unless told not to, which showed
	// as a white panel around the card: it paints nothing here.
	c.Root().Background(ui.Transparent)
	root := ui.Column(c).Fill().Padding(cardShadowPad)
	if up {
		root.Justify(ui.End)
	}
	root.Children(func() {
		if card == nil {
			return
		}
		panel := ui.Column(c).Shrink(0).Radius(12).Clip().
			Background(pal.bg).Border(1, pal.border).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.18))
		if room > 0 {
			panel.MaxHeight(float32(room))
		}
		panel.Children(func() { a.resultCardContent(c, pal, card, copied) })
	})
}

// resultCardContent is what the card shows, measured as it lays out: the
// card takes the height of it.
func (a *app) resultCardContent(c *ui.Context, pal palette, card *resultCard, copied bool) {
	inner := ui.Column(c).Shrink(0).Padding(14, cardPad, 12, cardPad)
	inner.Children(func() {
		if card.Word {
			a.cardWordBody(c, pal, card)
		} else {
			a.cardTextBody(c, pal, card)
		}
		a.cardFooter(c, pal, card, copied)
	})
	// The card takes the height its content measured. What an element
	// measured shows only in the next frame, so when this frame laid the
	// content out at another height than the last one — a line streamed
	// in, the translation ended or failed, a section folded — it asks for
	// that frame at once rather than waiting for the pointer to move.
	last := inner.Bounds().H
	if last > 0 && a.cardBodyH > 0 {
		a.cardChrome = int(math.Ceil(float64(last - a.cardBodyH)))
	}
	if last > 0 {
		a.fitResultCard(int(math.Ceil(float64(last))))
		a.revealResultCard(c)
	}
	inner.Draw(func(_ *ui.Painter, r ui.Rect) {
		if math.Abs(float64(r.H-last)) > 0.5 {
			c.Invalidate()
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

// cardTextBody draws a translation as it streams. Every sentence of the
// selection shows from the start, its English small and grey with a bar
// where its Chinese will be, so the card has the shape it ends with; each
// Chinese then takes its bar's place, and the grammar comes in under it.
func (a *app) cardTextBody(c *ui.Context, pal palette, card *resultCard) {
	it := card.Item
	a.mu.Lock()
	parts := snapshotParts(it.cards)
	// The sentences the card's words pick from and ask about are the item's
	// own, which stay put; what the card draws is the copy above.
	ids := make([]*Sentence, len(it.cards))
	for i, part := range it.cards {
		ids[i] = &part.s
	}
	status, errText, retrying := it.Status, it.Err, it.retrying
	analyzing, note := it.analyzing, it.Note
	grammarHidden := a.cfg.CardGrammarHidden
	treeOpen := a.cfg.CardTreeExpanded
	translateOnly := a.cfg.TranslateOnly()
	a.mu.Unlock()

	// The finished sentences are the model's; after them comes the one being
	// written, in the selection's own words so it does not rewrite itself
	// while the model repeats it, and then the selection's sentences still to
	// come, each with a bar for its Chinese. Once the translation is done
	// only the model's sentences are left.
	var doneEN []string
	streamEN, streaming := "", false
	for _, part := range parts {
		if part.done {
			doneEN = append(doneEN, part.s.EN)
		} else {
			streamEN, streaming = part.s.EN, true
		}
	}
	plan := planCardRows(card.Sel.Text, doneEN, streamEN, streaming)
	if status == "done" {
		plan.pending = nil
	}
	total := len(parts) + len(plan.pending)
	a.cardStatusRow(c, pal, status, retrying, analyzing, len(doneEN), total)

	a.cardBody(c, pal, 8, func() {
		for j := 0; j < total; j++ {
			var part *cardPart
			var id *Sentence
			en := ""
			switch {
			case j < len(parts):
				part, id = &parts[j], ids[j]
				en = part.s.EN
				if !part.done && plan.streamEN != "" {
					en = plan.streamEN
				}
			default:
				en = plan.pending[j-len(parts)]
			}
			a.cardSentence(c, pal, it, part, id, en, j, status, grammarHidden, treeOpen, translateOnly)
		}
		if note != "" {
			ui.Text(c, note).FontSize(12).LineHeight(1.5).TextColor(pal.muted).Margin(2, 0, 0, 0)
		}
		if status == "error" && errText != "" {
			msg := "翻译失败：" + errText
			if errText == connDroppedMsg {
				msg = errText
			}
			ui.Column(c).Padding(8, 12).Radius(10).Margin(2, 0, 0, 0).
				Background(pal.orange.Alpha(0.08)).
				Children(func() {
					ui.Text(c, msg).FontSize(12).LineHeight(1.5).
						TextColor(pal.orange).Selectable()
				})
		}
	})
}

// cardStatusRow is the card's head: what it is, how far the translation has
// got, and the close mark. The row keeps its height whatever it says, and
// the progress fades out when the translation ends rather than taking the
// row's shape with it.
func (a *app) cardStatusRow(c *ui.Context, pal palette, status string, retrying, analyzing bool, done, total int) {
	ui.Row(c).AlignItems(ui.Center).Gap(8).Height(28).Children(func() {
		ui.Text(c, "译文").FontSize(12).FontWeight(600).TextColor(pal.muted)
		if status == "loading" {
			label, col := "翻译中…", pal.muted.Alpha(0.8)
			if total > 1 {
				label = fmt.Sprintf("翻译中 · 第 %d/%d 句", min(done+1, total), total)
			}
			if analyzing {
				label = "语法分析中…"
			}
			if retrying {
				label, col = "连接断开，正在重试…", pal.orange
			}
			progress := ui.Row(c.Key("card-progress")).AlignItems(ui.Center).Gap(6).Shrink(0)
			progress.Transition(ui.ElementTransition{
				Duration: 300 * time.Millisecond,
				// Only the fade: a row that animated its size laid its
				// label out narrower while it grew to the new words.
				Colors: true,
				Exit:   &ui.Motion{Opacity: 0},
			})
			progress.Children(func() {
				spinnerRing(c, pal)
				ui.Text(c, label).FontSize(11).TextColor(col).Shrink(0)
			})
		}
		ui.Spacer(c)
		a.cardClose(c, pal)
	})
}

// cardSourceSentences is the selection cut into its sentences, each keeping
// its stop, as the card guesses them before the model writes them back.
func cardSourceSentences(text string) []string {
	words := strings.Fields(text)
	return joinSpans(words, sentenceSpans(words))
}

// cardEstimateH is about how tall a translation's card will be before it
// has drawn: its sentences in small grey lines, each with a bar for its
// Chinese, under the head and over the buttons. The first frame measures
// the real height; this only keeps the card from opening short and
// jumping to it.
func cardEstimateH(text string) int {
	const charsPerLine = 62
	h := 14 + 28 + 8 + 12 + 44 // padding, head, gap, padding, buttons
	for _, s := range cardSourceSentences(text) {
		lines := (len([]rune(s)) + charsPerLine - 1) / charsPerLine
		h += lines*22 + 30 + 14 // English, the bar for the Chinese, the gap
	}
	return min(h, cardBodyMax+110)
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

// cardSentence draws one sentence: its English word by word, what was
// looked up or picked in it, its Chinese or the bar that holds its place, and,
// in 分析, its grammar as far as it has been written. part is nil for a sentence the
// model has not reached.
func (a *app) cardSentence(c *ui.Context, pal palette, it *item, part *cardPart, id *Sentence, en string, index int, status string, grammarHidden, treeOpen, translateOnly bool) {
	ui.Column(c).Margin(0, 0, 14, 0).Children(func() {
		if en != "" {
			a.cardWords(c, pal, it, id, en, index)
		}
		a.cardWordLookup(c, pal, it, index, en)
		a.cardPhraseBar(c, pal, id)
		a.cardExplain(c, pal, id)
		zh := ""
		if part != nil {
			zh = part.s.ZH
		}
		switch {
		case zh != "":
			ui.Text(c, zh).FontSize(15).LineHeight(1.7).TextColor(pal.text).Selectable().Margin(4, 0, 0, 0)
		case status == "loading":
			cardSkeleton(c, pal)
		}
		if part == nil {
			return
		}
		s := &part.s
		if translateOnly || len(s.Analysis.Chunks) == 0 && s.Structure == "" && strings.TrimSpace(s.Tip) == "" {
			return
		}
		a.cardGrammar(c, pal, it, s, index, grammarHidden, treeOpen)
	})
}

// cardSkeleton holds the place of a Chinese line still to come, one line
// tall, so the card does not grow when it arrives.
func cardSkeleton(c *ui.Context, pal palette) {
	bar := ui.Box(c).Height(14).Width(260).Radius(4).Margin(10, 0, 6, 0)
	t := bar.Loop("pulse", 1200*time.Millisecond, ui.Linear)
	bar.Background(pal.border.Alpha(0.55 + 0.45*float32(math.Abs(math.Cos(float64(t)*math.Pi)))))
}

// cardWords draws a sentence's English as words, as the main window does:
// each lights up under the pointer and looks itself up when clicked, and a
// drag across several picks them out for the bar under the sentence. id is
// the sentence they belong to, nil before the model has reached it: its
// words can be looked up then but not yet picked.
func (a *app) cardWords(c *ui.Context, pal palette, it *item, id *Sentence, en string, index int) {
	tokens := wordTokens(en)
	boxes := make([]ui.Rect, len(tokens))
	pressed := false
	ptrX, ptrY := float32(0), float32(0)
	sel := a.currentSelection()
	if sel != nil && !sel.Card {
		sel = nil
	}
	ui.Row(c).Wrap().GapX(2.5).GapY(0).AlignItems(ui.Baseline).Children(func() {
		for i, token := range tokens {
			w := ui.Text(c, token.text).FontSize(13).LineHeight(1.65).
				TextColor(pal.muted).Radius(3).Padding(0, 1)
			if !token.word {
				continue
			}
			boxes[i] = w.Bounds()
			if w.Pressed() {
				pressed = true
			}
			if w.Pressed() || (id != nil && a.wordDrag.active && a.wordDrag.card && a.wordDrag.sent == id && i == a.wordDrag.from) {
				px, py, _ := w.PointerPosition()
				ptrX, ptrY = boxes[i].X+px, boxes[i].Y+py
			}
			switch {
			case id != nil && (a.wordDrag.lights(id, true, i) || sel.covers(id, i)):
				w.Background(pal.primary.Alpha(0.22)).TextColor(pal.text)
			case w.Hovered():
				w.Background(pal.primary.Alpha(0.14)).TextColor(pal.text)
			}
			w.Cursor(ui.CursorPointer)
			if word := cleanWord(token.text); word != "" && w.Clicked() {
				a.openWordPopup(word, it, index, i, it.SourceApp, it.SourceURL)
			}
		}
	})
	hovered := -1
	for i, b := range boxes {
		if b.W > 0 && b.Contains(ptrX, ptrY) {
			hovered = i
			break
		}
	}
	a.trackWordDrag(it, id, index, tokens, pressed, hovered)
}

// cardWordLookup is a word clicked in the sentence, looked up in place under
// it: the card is too small for the main window's popup to hang beside it.
func (a *app) cardWordLookup(c *ui.Context, pal palette, it *item, index int, contextText string) {
	a.mu.Lock()
	pop := a.wordPop
	ok := pop != nil && pop.Card && pop.Item == it && pop.Sentence == index
	var loading bool
	var errText string
	var res wordResult
	if ok {
		loading, errText = pop.Loading, pop.Err
		if pop.Result != nil {
			res = *pop.Result
		}
	}
	a.mu.Unlock()
	if !ok {
		return
	}
	ui.Column(c).Margin(6, 0, 2, 0).Padding(8, 10).Radius(8).Gap(4).
		Background(pal.bg).Border(1, pal.border).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).Children(func() {
			word := pop.Word
			if res.Word != "" {
				word = res.Word
			}
			ui.Text(c, word).Font(fontSerif).FontSize(16).FontWeight(600).TextColor(pal.text)
			switch {
			case loading:
				spinnerRing(c, pal)
				ui.Text(c, "查询中…").FontSize(12).TextColor(pal.muted)
			case errText != "":
				ui.Text(c, errText).FontSize(12).TextColor(pal.orange).Shrink(1)
			case res.Phonetic != "":
				ui.Text(c, plainText(res.Phonetic)).FontSize(12).TextColor(pal.muted)
			}
			ui.Spacer(c)
			if !loading && errText == "" && res.Word != "" {
				if iconButton(c, pal, iconVolume, "播放发音", pal.muted) {
					a.pronounce(res)
				}
				starButton(c, pal, a.isSaved(res.Word), func() { a.toggleVocab(&res, contextText) })
			}
			if iconButton(c, pal, iconX, "关闭", pal.muted) {
				a.closeWordPopup()
			}
		})
		if loading || errText != "" {
			return
		}
		for k, m := range res.Meanings {
			if k >= 2 {
				break
			}
			gloss := strings.TrimSpace(m.ZH)
			if gloss == "" && len(m.Senses) > 0 {
				gloss = m.Senses[0].Definition
			}
			if gloss == "" {
				continue
			}
			ui.Row(c).AlignItems(ui.Baseline).Gap(6).Children(func() {
				if pos := shortPos(m.Pos); pos != "" {
					ui.Text(c, pos).FontSize(11).TextColor(pal.muted)
				}
				ui.Text(c, gloss).FontSize(12.5).LineHeight(1.5).TextColor(pal.text).Shrink(1)
			})
		}
	})
}

// cardPhraseBar is the bar under a sentence whose words were dragged across:
// the phrase, and what can be done with it.
func (a *app) cardPhraseBar(c *ui.Context, pal palette, id *Sentence) {
	sel := a.currentSelection()
	if id == nil || sel == nil || !sel.Card || sel.Sentence != id {
		return
	}
	ui.Row(c).AlignItems(ui.Center).Gap(2).Margin(6, 0, 2, 0).Padding(3, 4, 3, 10).Radius(8).
		Background(pal.bg).Border(1, pal.border).Children(func() {
		ui.Text(c, "「"+truncate(sel.Text, 36)+"」").FontSize(12).TextColor(pal.muted).Grow(1).Shrink(1)
		if barButton(c, pal, iconLightbulb, "解释", "问 AI：解释选中的部分") {
			a.explainInCard(sel)
			return
		}
		if barButton(c, pal, iconClipboard, "复制", "复制选中的部分") {
			a.copySelection(c, sel)
			return
		}
		if barButton(c, pal, iconVolume, "朗读", "朗读选中的部分") {
			a.speakSelection(sel)
		}
		if barButton(c, pal, iconX, "", "取消选择") {
			a.clearSelection()
		}
	})
}

// explainInCard asks about a phrase picked in the card at once: the card
// has no room for the question box the main window shows first.
func (a *app) explainInCard(p *phraseSelection) {
	a.clearSelection()
	a.openExplain(p.Item, p.Sentence, p.Index, p.Text)
	a.askExplain()
}

// cardExplain is the answer about a phrase picked in the sentence, under it.
func (a *app) cardExplain(c *ui.Context, pal palette, id *Sentence) {
	a.mu.Lock()
	e := a.explain
	ok := id != nil && e != nil && e.Card && e.Open && e.Sentence == id
	var selected, answer, errText string
	var loading bool
	if ok {
		selected, answer, errText, loading = e.Selected, e.Answer, e.Err, e.Loading
	}
	a.mu.Unlock()
	if !ok {
		return
	}
	ui.Column(c).Margin(6, 0, 2, 0).Padding(8, 10).Radius(8).Gap(4).
		Background(pal.primary.Alpha(0.07)).Children(func() {
		ui.Row(c).AlignItems(ui.Start).Gap(8).Children(func() {
			ui.Text(c, "「"+truncate(selected, 60)+"」："+answer).FontSize(12.5).LineHeight(1.6).
				TextColor(pal.text).Selectable().Grow(1).Shrink(1)
			if iconButton(c, pal, iconX, "关闭", pal.muted) {
				a.closeExplain()
			}
		})
		if loading && answer == "" {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				spinnerRing(c, pal)
				ui.Text(c, "解释中…").FontSize(12).TextColor(pal.muted)
			})
		}
		if errText != "" {
			ui.Text(c, errText).FontSize(12).TextColor(pal.orange)
		}
	})
}

// cardGrammar is a sentence's grammar in the card: a line that folds it, the
// structure and tense, the tree the main window draws, and the tip. The
// sentence itself is the English above, word by word.
func (a *app) cardGrammar(c *ui.Context, pal palette, it *item, s *Sentence, index int, hidden, treeOpen bool) {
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
	ui.Column(c).Margin(2, 0, 0, 0).Children(func() {
		cardTags(c, pal, s)
		if len(s.Analysis.Chunks) > 0 {
			ui.Column(c).Margin(6, 0, 0, 0).Children(func() {
				// The same rule while it streams as once it is done, so the
				// tree does not open or fold itself at the end.
				a.treeFoldTop = !treeOpen
				a.renderTree(c, pal, s.Analysis.Chunks, fmt.Sprintf("card-%d-%d", it.ID, index), 0)
				a.treeFoldTop = false
			})
		}
		cardTip(c, pal, tipWithDoubt(s))
	})
}

// setCardGrammarHidden folds or opens the grammar in every card from now on,
// and keeps the choice.
func (a *app) setCardGrammarHidden(hidden bool) {
	a.mu.Lock()
	a.cfg.CardGrammarHidden = hidden
	a.mu.Unlock()
	go func() {
		if err := a.cfg.Save(); err != nil {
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
		if a.cardFailed(card) && cardButton(c, pal, "重试", true) {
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
// what shows, a line under it says so, and a click on it scrolls down. A
// body that scrolls keeps that line's room all the way down, the line only
// fading once the end shows: the card takes the height of what it shows,
// and a line that came and went grew and shrank the card as it scrolled.
func (a *app) cardBody(c *ui.Context, pal palette, top float32, children func()) {
	body := ui.Scroll(c).ScrollbarInsets(6, 2, 6, 0).MaxHeight(cardBodyLimit(a.cardFrameRoom, a.cardChrome)).
		Margin(top, 0, 0, 0).TrackScroll(&a.cardScroll)
	body.Children(func() {
		ui.Column(c).Padding(0, scrollbarWidth, 0, 0).Children(children)
	})
	a.cardBodyH = body.Bounds().H
	if a.cardScroll.MaxY <= 1 {
		return
	}
	below := a.cardScroll.Y < a.cardScroll.MaxY-1
	more := ui.Row(c.Key("card-more")).AlignItems(ui.Center).Justify(ui.Center).Gap(4).Padding(3, 0).
		Radius(6).BorderWidth(1, 0, 0, 0).BorderColor(pal.border)
	more.Children(func() {
		ui.Icon(c, iconChevronDown).FontSize(9).TextColor(pal.muted)
		ui.Text(c, "下面还有内容").FontSize(11).TextColor(pal.muted)
	})
	if !below {
		more.Opacity(0).PassThrough()
		return
	}
	more.Cursor(ui.CursorPointer)
	if more.Hovered() {
		more.Background(pal.text.Alpha(0.04))
	}
	more.Label("向下滚动")
	if more.Clicked() {
		a.cardScroll.ScrollTo(a.cardScroll.X, a.cardScroll.Y+cardBodyMax*0.8, ui.Smooth)
	}
}

// cardBodyMin is the least height the card's body scrolls in, however
// little room the card has.
const cardBodyMin = 60

// cardBodyLimit is the most height the card's body takes: cardBodyMax, or
// less when the card has less room on its side of the selection than its
// body and the rest of it, chrome, need, as near the edge of the screen. The
// body then scrolls within what is left, rather than the card cutting off
// its buttons and the end of the body. room and chrome are 0 until known.
func cardBodyLimit(room, chrome int) float32 {
	limit := float32(cardBodyMax)
	if room > 0 && chrome > 0 {
		// The card's border takes a point above and below.
		limit = min(limit, max(float32(room-chrome-2), cardBodyMin))
	}
	return limit
}

// cardTags is the structure and tense of a sentence, set close to the
// sentence they describe.
func cardTags(c *ui.Context, pal palette, s *Sentence) {
	tense := shownTense(s.Tense)
	if s.Structure == "" && tense == "" && s.Uncertain == "" {
		return
	}
	ui.Row(c).Wrap().Gap(6).Margin(8, 0, 2, 0).Children(func() {
		if s.Structure != "" {
			ui.Text(c, s.Structure).FontSize(11).TextColor(pal.muted).
				Padding(2, 8).Radius(4).Background(pal.secondaryBtn)
		}
		if tense != "" {
			ui.Text(c, tense).FontSize(11).TextColor(pal.tense).
				Padding(2, 8).Radius(4).Background(pal.secondaryBtn)
		}
		doubtPill(c, pal, s, 8)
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
		it = a.enqueueInCard(sel.Text, sel.source())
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
