package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// phraseSelection is a part of a sentence the reader picked by hand: dragged
// across its words, or selected as text in the card. It stays lit until the
// reader acts on it or lets it go, and the bar beside it holds what can be
// done with it — nothing is asked of the AI until the reader says so.
type phraseSelection struct {
	Item     *item
	Sentence *Sentence
	Index    int
	// From and To are the words it covers, From first. A selection made as
	// text in the card has no words of its own: both are -1, and the bar
	// hangs from the card.
	From, To int
	Text     string
	// Card is a pick made in the result card, which shows its bar.
	Card bool
}

// covers reports whether the word at i of the sentence is part of the
// selection.
func (p *phraseSelection) covers(s *Sentence, i int) bool {
	return p != nil && p.Sentence == s && p.From >= 0 && i >= p.From && i <= p.To
}

// phraseLookupWords is the longest selection the bar offers to look up as an
// entry: past it the dictionary has nothing, and 翻译 is what fits.
const phraseLookupWords = 4

// selectPhrase holds a selection and shows the bar for it.
func (a *app) selectPhrase(it *item, s *Sentence, index, from, to int, text string) {
	text = strings.TrimSpace(text)
	if text == "" || s == nil {
		return
	}
	if from > to {
		from, to = to, from
	}
	a.mu.Lock()
	a.selection = &phraseSelection{Item: it, Sentence: s, Index: index, From: from, To: to, Text: text, Card: a.drawingCard}
	a.wordPop = nil // one thing hangs from the sentence at a time
	a.mu.Unlock()
	a.refresh()
}

// dismissedText is text selected in a card whose bar was closed: it stays
// let go while the same text is still selected there, rather than bringing the
// bar back on the next frame.
type dismissedText struct {
	sentence *Sentence
	text     string
}

// clearSelection lets the selection go and takes the bar away.
func (a *app) clearSelection() {
	a.mu.Lock()
	a.dropSelectionLocked(a.selection)
	a.mu.Unlock()
	a.refresh()
}

// dropSelectionLocked lets p go when it is still the selection.
func (a *app) dropSelectionLocked(p *phraseSelection) {
	if p == nil || a.selection != p {
		return
	}
	if p.From < 0 {
		a.dismissedSel = dismissedText{sentence: p.Sentence, text: p.Text}
	}
	a.selection = nil
}

// currentSelection is the selection being shown, or nil.
func (a *app) currentSelection() *phraseSelection {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.selection
}

// The bar's actions. Each lets the selection go once it has run, so the bar
// never stays over the answer it asked for.

func (a *app) explainSelection(p *phraseSelection) {
	a.clearSelection()
	a.openExplain(p.Item, p.Sentence, p.Index, p.Text)
}

func (a *app) lookUpSelection(p *phraseSelection) {
	a.clearSelection()
	var app, url string
	if p.Item != nil {
		app, url = p.Item.SourceApp, p.Item.SourceURL
	}
	a.lookUpWord(p.Text, app, url)
}

func (a *app) translateSelection(p *phraseSelection) {
	a.clearSelection()
	it := a.enqueue(p.Text, "paste")
	if p.Item != nil {
		a.noteSource(it, p.Item.SourceApp, p.Item.SourceURL)
	}
}

func (a *app) speakSelection(p *phraseSelection) {
	a.pronounce(wordResult{Word: p.Text})
}

func (a *app) copySelection(c *ui.Context, p *phraseSelection) {
	// Clipboard mode would translate the copy as if the reader had made it in
	// another app; the monitor is told it is ours.
	if a.monitor != nil {
		a.monitor.noteOwnCopy(p.Text)
	}
	c.Services().WriteClipboard(p.Text)
	a.clearSelection()
	a.setStatus("已复制：" + truncate(p.Text, 40))
}

// selectionBar draws the bar beside the selection, when the selection is the
// one hanging from this anchor: the last word it covers, or — for text
// selected in the card — the card itself.
func (a *app) selectionBar(c *ui.Context, pal palette, anchor ui.Element, p *phraseSelection) {
	if p == nil {
		return
	}
	open := true
	ui.Popover(c, anchor, &open, func() {
		ui.Row(c).Gap(2).Padding(4).AlignItems(ui.Center).
			Radius(9).Background(pal.bg).Border(1, pal.border).
			Shadow(0, 8, 22, 0, ui.RGBA(0, 0, 0, 0.16)).
			Children(func() {
				if barButton(c, pal, iconLightbulb, "解释", "问 AI：解释选中的部分") {
					a.explainSelection(p)
					return
				}
				if len(strings.Fields(p.Text)) <= phraseLookupWords {
					if barButton(c, pal, iconBook, "查词", "当作词条查询") {
						a.lookUpSelection(p)
						return
					}
				}
				if barButton(c, pal, iconTranslate, "翻译", "单独翻译选中的部分") {
					a.translateSelection(p)
					return
				}
				if barButton(c, pal, iconVolume, "朗读", "朗读选中的部分") {
					a.speakSelection(p)
				}
				if barButton(c, pal, iconClipboard, "复制", "复制选中的部分") {
					a.copySelection(c, p)
					return
				}
				ui.Box(c).Size(1, 16).Margin(0, 3).Background(pal.border)
				if barButton(c, pal, iconX, "", "取消选择") {
					a.clearSelection()
				}
			})
	})
	if !open {
		// Pressing outside the bar, or Escape, lets the selection go.
		a.mu.Lock()
		a.dropSelectionLocked(p)
		a.mu.Unlock()
		a.refresh()
	}
}

// barButton is one action of the selection bar: an icon and, when it has
// one, a short label beside it.
func barButton(c *ui.Context, pal palette, icon *ui.SVG, label, tip string) bool {
	el := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(4, 7).Radius(6).
		Cursor(ui.CursorPointer)
	if el.Hovered() {
		el.Background(pal.text.Alpha(0.07))
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(pal.muted)
		if label != "" {
			ui.Text(c, label).FontSize(12).TextColor(pal.text)
		}
	})
	name := label
	if name == "" {
		name = tip
	}
	el.Tooltip(tip).Label(name)
	return el.Clicked()
}
