package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

// wordPopState is the popup that shows a word looked up where it was clicked,
// as the page's words did: the reading list stays as it was.
type wordPopState struct {
	Open    bool
	Word    string
	Loading bool
	Result  *wordResult
	Err     string
}

// openWordPopup looks a word up and shows it beside the word itself.
func (a *app) openWordPopup(word string, it *item, appName, url string) {
	if word == "" {
		return
	}
	a.mu.Lock()
	a.wordPop = &wordPopState{Open: true, Word: word, Loading: true}
	pop := a.wordPop
	a.mu.Unlock()
	a.refresh()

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

// wordPopup draws the popup under the word it explains, when that word is the
// one being looked up. The word's own line holds everything one does with it —
// hear it, keep it — in two small marks, so the meanings below get the room.
func (a *app) wordPopup(c *ui.Context, pal palette, anchor ui.Element, word string, contextText string) {
	a.mu.Lock()
	pop := a.wordPop
	a.mu.Unlock()
	if pop == nil || pop.Word != word {
		return
	}

	open := pop.Open
	ui.Popover(c, anchor, &open, func() {
		ui.Column(c).Width(320).Padding(14, 14, 12, 14).Gap(0).
			Radius(12).Background(pal.bg).Border(1, pal.border).
			Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.18)).
			Children(func() {
				a.mu.Lock()
				loading, errText := pop.Loading, pop.Err
				var result wordResult
				if pop.Result != nil {
					result = *pop.Result
				}
				a.mu.Unlock()
				saved := a.isSaved(word)

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, word).Font(fontSerif).FontSize(18).FontWeight(600).TextColor(pal.text)
					if result.Phonetic != "" {
						ui.Text(c, plainText(result.Phonetic)).FontSize(11).TextColor(pal.muted)
					}
					ui.Spacer(c)
					if loading || errText != "" {
						return
					}
					if iconButton(c, pal, iconVolume, "播放发音", pal.muted) {
						a.pronounce(result)
					}
					starButton(c, pal, saved, func() { a.toggleVocab(&result, contextText) })
				})

				switch {
				case loading:
					ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(10, 0, 2, 0).Children(func() {
						ui.Spinner(c).Size(11, 11)
						ui.Text(c, "查询中…").FontSize(12).TextColor(pal.muted)
					})
					return
				case errText != "":
					ui.Text(c, errText).FontSize(12).TextColor(pal.orange).Margin(10, 0, 2, 0)
					return
				}

				if len(result.Meanings) == 0 {
					return
				}
				ui.Box(c).Height(1).FillWidth().Background(pal.border.Alpha(0.7)).
					Margin(10, 0, 10, 0)

				for i, meaning := range result.Meanings {
					if i >= 4 {
						break
					}
					ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(7).
						Margin(0, 0, 5, 0).Children(func() {
						if pos := plainText(meaning.Pos); pos != "" {
							col, _ := pal.roleColor(pos)
							ui.Text(c, pos).FontSize(10).TextColor(col).
								Padding(1, 5).Radius(3).Background(col.Alpha(0.15))
						}
						if zh := plainText(meaning.ZH); zh != "" {
							ui.Text(c, zh).FontSize(12).TextColor(pal.text)
						} else if len(meaning.Senses) > 0 {
							ui.Text(c, plainText(meaning.Senses[0].Definition)).
								FontSize(12).TextColor(pal.text)
						}
					})
				}

				if len(result.Meanings) > 4 {
					ui.Text(c, "更多释义见查词卡片").
						FontSize(10).TextColor(pal.muted.Alpha(0.7)).Margin(2, 0, 0, 0)
				}
			})
	})
	if !open {
		a.closeWordPopup()
	}
}
