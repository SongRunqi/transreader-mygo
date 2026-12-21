package main

import (
	"github.com/egoist/mygo/ui"
)

// wordCard shows a looked-up word as a dictionary entry: no card of its own,
// so in the results list it reads as a page rather than a panel.
func (a *app) wordCard(c *ui.Context, pal palette, it *item) {
	ui.Column(c).Padding(14, 12, 2, 12).MaxWidth(680).Children(func() {
		if it.Word == nil || it.Status == "loading" {
			ui.Text(c, "查询中…").FontSize(13).TextColor(pal.muted)
			return
		}
		w := it.Word
		if w.Error != "" {
			ui.Text(c, w.Error).FontSize(13).TextColor(pal.orange)
			return
		}
		a.wordEntry(c, pal, w, it.Text, false)
	})
}

// addVocab saves a word with the meaning the popup shows.
func (a *app) addVocab(w *wordResult, context string) {
	entry := vocabEntry{Word: w.Word, Context: truncate(context, 200)}
	if len(w.Meanings) > 0 {
		entry.Pos = w.Meanings[0].Pos
		entry.ZH = w.Meanings[0].ZH
		if len(w.Meanings[0].Senses) > 0 {
			entry.Meaning = w.Meanings[0].Senses[0].Definition
		}
	}
	added, err := a.vocab.add(entry)
	switch {
	case err != nil:
		a.setStatus("保存失败：" + err.Error())
	case added:
		a.setStatus("已加入词库：" + w.Word)
	default:
		a.setStatus("词库里已有：" + w.Word)
	}
	a.reloadVocab()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
