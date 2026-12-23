package main

import (
	"log"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

// Every way text reaches the app ends in the same place: the result card,
// beside where the reader is looking. A selection the monitor reads shows the
// bar first, or the card at once when the settings say so; a capture, the
// clipboard and PopClip open the card at the pointer. The main window keeps
// the history and the learning, and comes up only when the reader asks for it.

// overlayShown reports whether the bar or the card shows, which is when the
// pointer watch looks after them.
func (a *app) overlayShown() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.bar != nil || a.card != nil
}

// selectionMade takes a selection the monitor read. It shows the bar, or,
// when the settings say to answer at once, the card; a selection longer than
// the long-text threshold always shows the bar first, so that pressing 翻译 is
// the reader's yes to translating it. It reports whether the card opened.
func (a *app) selectionMade(sel barSelection) bool {
	long := a.cfg.LongTextThreshold > 0 && len(sel.Text) > a.cfg.LongTextThreshold
	if a.cfg.SelectionBarEnabled() || long {
		a.offerSelection(sel)
		return false
	}
	a.hideFloatBar()
	word := wordRe.MatchString(sel.Text)
	a.openResultCard(sel, word)
	if card := a.currentCard(); card != nil && !word {
		a.watchForCopy(card.Item, sel.Text)
	}
	return true
}

// answerAtPointer answers text that came from outside a selection — a
// capture, the clipboard, PopClip — in the card at the pointer, instead of
// bringing the main window up over what the reader was doing. The card
// belongs to the app in front, and goes when another app comes forward.
func (a *app) answerAtPointer(text, appName, source string) {
	sel := barSelection{Text: text, App: appName, Source: source}
	if a.desktop != nil {
		if front, err := a.desktop.FocusedApp(); err == nil {
			sel.PID = front.PID
			if sel.App == "" {
				sel.App = front.Name
			}
		}
	}
	if p, ok := a.cursorPoint(); ok {
		sel.At, sel.HasPoint = p, true
	}
	a.hideFloatBar()
	a.openResultCard(sel, wordRe.MatchString(text))
}

// clipboardMu is held by everything that copies a selection or pastes
// through the clipboard, from saving what it held to putting it back. The
// monitor and the writing assist run on goroutines of their own, and two of
// them pressing Cmd+C and restoring the clipboard at once crashed the app in
// the system's pasteboard code.
var clipboardMu sync.Mutex

// keepClipboard saves what the clipboard holds and returns what puts it
// back: the monitor's Cmd+C and the writing assist's paste go through the
// clipboard, and neither should cost the reader what they had copied.
func (a *app) keepClipboard() func() {
	if a.clipKeeper == nil {
		return func() {}
	}
	return a.clipKeeper()
}

// keepSystemClipboard is the keeper the running app uses: every
// representation the clipboard offers, written back as it was.
func keepSystemClipboard() func() {
	data, err := mygo.Clipboard.Read()
	if err != nil {
		return func() {}
	}
	return func() {
		if err := mygo.Clipboard.Write(data); err != nil {
			log.Printf("clipboard: putting back failed: %v", err)
		}
	}
}

// pasteSettle is how long after a paste the clipboard is put back: the app
// pasted into reads it when it handles Cmd+V, a moment after it is sent.
const pasteSettle = 600 * time.Millisecond
