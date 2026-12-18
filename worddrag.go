package main

import "strings"

// wordDrag picks the words of a sentence the pointer drags across, as the page
// let the reader select a phrase with the pointer.
type wordDrag struct {
	active bool
	item   *item
	sent   *Sentence
	index  int
	from   int
	to     int
	card   bool // started in the result card
}

// highlights reports whether the word at i is part of the phrase being picked.
func (d wordDrag) highlights(i int) bool {
	if !d.active {
		return false
	}
	lo, hi := d.from, d.to
	if lo > hi {
		lo, hi = hi, lo
	}
	return i >= lo && i <= hi
}

// lights reports whether the word at i of s, drawn in the card or the main
// window, is part of the phrase being picked.
func (d wordDrag) lights(s *Sentence, card bool, i int) bool {
	return d.active && d.sent == s && d.card == card && d.highlights(i)
}

// rangeOf is the span of words the drag covers, lo first.
func (d wordDrag) rangeOf() (int, int) {
	lo, hi := d.from, d.to
	if lo > hi {
		lo, hi = hi, lo
	}
	return lo, hi
}

// trackWordDrag starts a drag on the word pressed this frame, follows the
// pointer while it stays down, and keeps the words as the selection when it is
// let go over more than one word.
func (a *app) trackWordDrag(it *item, s *Sentence, index int, tokens []wordToken, pressed bool, hovered int) {
	if s == nil {
		return
	}
	// Only the sentence a drag started in, in the window it started in,
	// follows or ends it: every other sentence draws with the pointer up.
	if !pressed && a.wordDrag.active && (a.wordDrag.sent != s || a.wordDrag.card != a.drawingCard) {
		return
	}
	switch {
	case pressed && hovered >= 0:
		if !a.wordDrag.active || a.wordDrag.sent != s || a.wordDrag.card != a.drawingCard {
			a.wordDrag = wordDrag{active: true, item: it, sent: s, index: index, from: hovered, to: hovered, card: a.drawingCard}
			// A new press starts a new pick: the one before lets go.
			if a.currentSelection() != nil {
				a.clearSelection()
			}
			return
		}
		a.wordDrag.to = hovered
	case a.wordDrag.active:
		// The pointer went up: the phrase is what the drag covered. The word
		// it let go over is known now, as the press reports its last moves
		// then.
		drag := a.wordDrag
		if hovered >= 0 {
			drag.to = hovered
		}
		a.wordDrag = wordDrag{}
		lo, hi := drag.from, drag.to
		if lo > hi {
			lo, hi = hi, lo
		}
		if lo == hi || drag.sent != s {
			return // one word is a click, which looks it up
		}
		var parts []string
		for i := lo; i <= hi && i < len(tokens); i++ {
			if tokens[i].word {
				parts = append(parts, tokens[i].text)
			}
		}
		if phrase := strings.Join(parts, " "); phrase != "" {
			// The phrase stays picked, with the bar of what to do with it:
			// explaining is one choice among them, not what letting go does.
			a.selectPhrase(drag.item, drag.sent, drag.index, lo, hi, phrase)
		}
	}
}
