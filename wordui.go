package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// A word's two small actions sit in the corner of its header, each an icon the
// width of a word: the text button they replace took a line of its own.

// iconButton is a square button holding one icon, for a word's header: the
// speaker and the star beside it.
func iconButton(c *ui.Context, pal palette, icon *ui.SVG, tip string, color ui.Color) bool {
	el := ui.Row(c).Size(24, 24).Center().Radius(5)
	if el.Hovered() {
		el.Background(pal.text.Alpha(0.06))
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(13).TextColor(color)
	})
	el.Tooltip(tip).Label(tip).Cursor(ui.CursorPointer)
	return el.Clicked()
}

// starButton draws the mark that keeps a word: a hollow star while the word is
// loose, a solid gold one once it is in the vocabulary. Clicking it toggles
// between the two, so the word can be let go from where it was kept.
func starButton(c *ui.Context, pal palette, saved bool, onClick func()) {
	icon, color, tip := iconStar, pal.muted, "收藏到词库"
	if saved {
		icon, color, tip = iconStarFill, pal.star, "已收藏，点击取消收藏"
	}
	if iconButton(c, pal, icon, tip, color) {
		onClick()
	}
}

// toggleVocab keeps the word, or lets it go when it was kept already.
func (a *app) toggleVocab(w *wordResult, context string) {
	if a.vocab == nil || strings.TrimSpace(w.Word) == "" {
		return
	}
	if a.isSaved(w.Word) {
		removed, err := a.vocab.remove(w.Word)
		switch {
		case err != nil:
			a.setStatus("取消收藏失败：" + err.Error())
		case removed:
			a.setStatus("已取消收藏：" + w.Word)
		}
		a.reloadVocab()
		return
	}
	a.addVocab(w, context)
}

// isSaved reports whether the word is in the vocabulary already. It reads the
// list the 词库 tab shows, so drawing a word costs no file access.
func (a *app) isSaved(word string) bool {
	word = strings.ToLower(strings.TrimSpace(word))
	if word == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, w := range a.words {
		if strings.ToLower(strings.TrimSpace(w.Word)) == word {
			return true
		}
	}
	return false
}
