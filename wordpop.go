package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// wordPopState is the popup that shows a word looked up where it was clicked,
// as the page's words did: the reading list stays as it was.
type wordPopState struct {
	Open bool
	Word string
	// The occurrence the popup hangs from — this item, this sentence, this
	// token — not every word spelled the same, which stands in other sentences.
	Item     *item
	Sentence int
	Token    int
	Loading  bool
	// Slow turns the spinner on when a lookup takes longer than a blink; until
	// then the popup stays closed, so a quick answer opens it fully formed.
	Slow   bool
	Result *wordResult
	Err    string
	// Card is a word clicked in the result card, which shows it in place.
	Card bool
}

// openWordPopup looks a word up and shows it beside the word itself.
func (a *app) openWordPopup(word string, it *item, sentence, token int, appName, url string) {
	if word == "" {
		return
	}
	a.mu.Lock()
	a.dropSelectionLocked(a.selection) // a click on one word ends a pick of several
	a.wordPop = &wordPopState{Open: true, Word: word, Item: it, Sentence: sentence, Token: token, Loading: true, Card: a.drawingCard}
	pop := a.wordPop
	a.mu.Unlock()
	a.refresh()

	go func() {
		time.Sleep(500 * time.Millisecond)
		a.mu.Lock()
		slow := a.wordPop == pop && pop.Loading
		if slow {
			pop.Slow = true
		}
		a.mu.Unlock()
		if slow {
			a.refresh()
		}
	}()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		result := lookupWord(ctx, a.cfg, a.client, word)
		a.mu.Lock()
		if a.wordPop != pop {
			a.mu.Unlock()
			return // another word was asked for meanwhile
		}
		pop.Loading = false
		pop.Result = &result
		if result.Error != "" {
			pop.Err = result.Error
		}
		store := a.store
		a.mu.Unlock()
		if result.Error == "" && store != nil {
			_ = store.saveWordLookup(time.Now(), result, appName, url)
		}
		a.refresh()
	}()
}

// closeWordPopup hides it.
func (a *app) closeWordPopup() {
	a.mu.Lock()
	a.wordPop = nil
	a.mu.Unlock()
	a.refresh()
}

// popupMaxHeight is the tallest the popup may be and still open on one side
// of the word it hangs from: half the room above or below it, less the gap.
func (a *app) popupMaxHeight(c *ui.Context) float32 {
	h := a.root.Bounds(c).H
	if h <= 0 {
		h = 700
	}
	max := (h - 100) / 2
	if max > 420 {
		max = 420
	}
	if max < 150 {
		max = 150
	}
	return max
}

// wordPopup draws the popup under the word it explains, when that word is the
// one being looked up. The word's own line holds everything one does with it —
// hear it, keep it — in two small marks, so the meanings below get the room.
func (a *app) wordPopup(c *ui.Context, pal palette, anchor ui.Element, word string, contextText string, it *item, sentence, token int) {
	a.mu.Lock()
	pop := a.wordPop
	a.mu.Unlock()
	if pop == nil || pop.Card || pop.Word != word ||
		pop.Item != it || pop.Sentence != sentence || pop.Token != token {
		return
	}

	a.mu.Lock()
	slow := pop.Slow
	a.mu.Unlock()
	if pop.Loading && !slow {
		return
	}

	open := pop.Open
	ui.Popover(c, anchor, &open, func() {
		ui.Column(c).Width(320).Padding(13, 0, 11, 0).Gap(0).
			Radius(11).Background(pal.bg).Border(1, pal.border).
			Shadow(0, 12, 30, 0, ui.RGBA(0, 0, 0, 0.16)).
			Children(func() {
				a.mu.Lock()
				loading, errText := pop.Loading, pop.Err
				var result wordResult
				if pop.Result != nil {
					result = *pop.Result
				}
				a.mu.Unlock()

				if loading || errText != "" {
					ui.Row(c).Gap(9).AlignItems(ui.Center).Padding(0, popupInset, 0, popupInset).Children(func() {
						ui.Text(c, word).Font(fontSerif).FontSize(wordPopSizes.word).
							FontWeight(600).TextColor(pal.text)
						if result.Phonetic != "" {
							ui.Text(c, plainText(result.Phonetic)).FontSize(wordPopSizes.phon).TextColor(pal.muted)
						}
					})
					if loading {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(10, popupInset, 2, popupInset).Children(func() {
							ui.Spinner(c).Size(11, 11)
							ui.Text(c, "查询中…").FontSize(12).TextColor(pal.muted)
						})
						return
					}
					ui.Text(c, errText).FontSize(12).TextColor(pal.orange).Margin(10, popupInset, 2, popupInset)
					return
				}

				a.wordEntry(c, pal, &result, contextText, true)
			})
	})
	if !open {
		a.closeWordPopup()
	}
}
