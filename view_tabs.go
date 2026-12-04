package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// wordCard shows a looked-up word: its phonetics, meanings by part of speech,
// examples, synonyms and related words, and a button that saves it.
func (a *app) wordCard(c *ui.Context, pal palette, it *item) {
	ui.Column(c).Padding(14, 12).Radius(12).
		Border(1, pal.border).Background(pal.tertiary).
		Shadow(0, 2, 8, 0, pal.shadow).
		Children(func() {
			if it.Word == nil || it.Status == "loading" {
				ui.Text(c, "查询中…").FontSize(13).TextColor(pal.muted)
				return
			}
			w := it.Word
			if w.Error != "" {
				ui.Text(c, w.Error).FontSize(13).TextColor(pal.orange)
				return
			}

			// The word, its phonetics and the two marks that act on it: say it
			// aloud, and keep it. The star fills in gold once the word is kept.
			saved := a.isSaved(w.Word)
			ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, w.Word).Font(fontSerif).FontSize(22).FontWeight(600).TextColor(pal.text)
				if w.Phonetic != "" {
					ui.Text(c, plainText(w.Phonetic)).FontSize(12).TextColor(pal.muted)
				}
				ui.Spacer(c)
				if iconButton(c, pal, iconVolume, "播放发音", pal.muted) {
					a.pronounce(*w)
				}
				starButton(c, pal, saved, func() { a.toggleVocab(w, it.Text) })
			})

			for _, meaning := range w.Meanings {
				ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(8).Margin(8, 0, 0, 0).
					Children(func() {
						if meaning.Pos != "" {
							pos := strings.TrimSuffix(meaning.Pos, ".")
							col, _ := pal.roleColor(strings.ToLower(pos))
							ui.Text(c, pos).FontSize(10).TextColor(col).
								Padding(1, 6).Radius(3).Background(col.Alpha(0.15))
						}
						if meaning.ZH != "" {
							ui.Text(c, plainText(meaning.ZH)).FontSize(14).TextColor(pal.text)
						}
					})
				for _, sense := range meaning.Senses {
					if sense.Definition == "" && len(sense.Examples) == 0 {
						continue
					}
					ui.Column(c).Margin(2, 0, 0, 16).Children(func() {
						if sense.Definition != "" {
							ui.Text(c, plainText(sense.Definition)).FontSize(12).TextColor(pal.muted).Selectable()
						}
						for _, ex := range sense.Examples {
							ui.Text(c, plainText(ex.EN)).Font(fontSerif).FontSize(12).TextColor(pal.text).
								Margin(3, 0, 0, 0).Selectable()
							if ex.ZH != "" {
								ui.Text(c, plainText(ex.ZH)).FontSize(11).TextColor(pal.muted.Alpha(0.8)).Selectable()
							}
						}
					})
				}
			}

			if len(w.Examples) > 0 {
				ui.Text(c, "例句").FontSize(11).FontWeight(600).TextColor(pal.muted).Margin(12, 0, 4, 0)
				for _, ex := range w.Examples {
					if ex.EN == "" {
						continue
					}
					ui.Text(c, ex.EN).Font(fontSerif).FontSize(12).TextColor(pal.text).Selectable()
					if ex.ZH != "" {
						ui.Text(c, plainText(ex.ZH)).FontSize(11).TextColor(pal.muted.Alpha(0.8)).Selectable()
					}
				}
			}
			if len(w.Synonyms) > 0 {
				ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(6).Margin(12, 0, 0, 0).Children(func() {
					ui.Text(c, "近义词").FontSize(11).TextColor(pal.muted)
					for _, s := range w.Synonyms {
						ui.Text(c, s).FontSize(11).TextColor(pal.primary)
					}
				})
			}
			if len(w.RelWords) > 0 {
				ui.Row(c).Wrap().AlignItems(ui.Baseline).Gap(6).Margin(4, 0, 0, 0).Children(func() {
					ui.Text(c, "相关词").FontSize(11).TextColor(pal.muted)
					for _, s := range w.RelWords {
						ui.Text(c, s).FontSize(11).TextColor(pal.primary)
					}
				})
			}
			ui.Text(c, "来源："+map[string]string{"youdao": "有道词典", "ai": "AI"}[w.Source]).
				FontSize(10).TextColor(pal.muted.Alpha(0.6)).Margin(10, 0, 0, 0)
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

// reloadVocab reads the word list for the 词库 tab.
func (a *app) reloadVocab() {
	if a.vocab == nil {
		return
	}
	words := a.vocab.list()
	a.mu.Lock()
	a.words = words
	a.mu.Unlock()
	a.refresh()
}

// vocabView lists the saved words, filtered by the search field.
func (a *app) vocabView(c *ui.Context, pal palette) {
	words := a.words
	query := strings.ToLower(strings.TrimSpace(a.search))
	if query != "" {
		filtered := words[:0:0]
		for _, w := range words {
			if strings.Contains(strings.ToLower(w.Word), query) ||
				strings.Contains(strings.ToLower(w.ZH), query) ||
				strings.Contains(strings.ToLower(w.Meaning), query) {
				filtered = append(filtered, w)
			}
		}
		words = filtered
	}

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 10).Gap(12).MaxWidth(900).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
					ui.Text(c, "词库").FontSize(16).FontWeight(600).TextColor(pal.text)
					ui.Text(c, fmt.Sprintf("%d 个", len(a.words))).FontSize(12).TextColor(pal.muted)
				})
				ui.TextInput(c, &a.search).Placeholder("搜索单词、释义…").Width(320)
				if len(words) == 0 {
					ui.Column(c).Padding(60, 20).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconJournal).FontSize(48).TextColor(pal.muted.Alpha(0.3))
						ui.Text(c, "词库为空").FontSize(16).TextColor(pal.muted)
						ui.Text(c, "双击翻译结果中的英文单词可查词并添加").FontSize(13).TextColor(pal.muted)
					})
					return
				}
				for _, w := range words {
					word := w.Word
					ui.Column(c).Padding(10, 12).Radius(8).Border(1, pal.border).
						Background(pal.tertiary).Children(func() {
						ui.Row(c).AlignItems(ui.Baseline).Gap(8).Children(func() {
							ui.Text(c, word).Font(fontSerif).FontSize(15).FontWeight(600).TextColor(pal.text)
							if w.Pos != "" {
								ui.Text(c, w.Pos).FontSize(10).TextColor(pal.muted)
							}
							if w.ZH != "" {
								ui.Text(c, plainText(w.ZH)).FontSize(12).TextColor(pal.text).Grow(1)
							} else {
								ui.Spacer(c)
							}
							if iconButton(c, pal, iconVolume, "播放发音", pal.muted) {
								a.pronounce(wordResult{Word: word})
							}
							if ui.Button(c, "删除").Clicked() {
								_, _ = a.vocab.remove(word)
								a.reloadVocab()
							}
						})
						if w.Meaning != "" {
							ui.Text(c, plainText(w.Meaning)).FontSize(11).TextColor(pal.muted).Selectable()
						}
						if w.Context != "" {
							ui.Text(c, w.Context).FontSize(11).TextColor(pal.muted.Alpha(0.7)).
								Margin(4, 0, 0, 0)
						}
					})
				}
			})
	})
}

// readingView lists the translations made before, newest first.
func (a *app) readingView(c *ui.Context, pal palette) {
	entries := a.history
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 10).Gap(14).MaxWidth(900).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				ui.Text(c, "阅读记录").FontSize(16).FontWeight(600).TextColor(pal.text)
				if len(entries) == 0 {
					ui.Column(c).Padding(60, 20).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconJournal).FontSize(48).TextColor(pal.muted.Alpha(0.3))
						ui.Text(c, "暂无阅读记录").FontSize(16).TextColor(pal.muted)
						ui.Text(c, "翻译内容将自动保存在这里").FontSize(13).TextColor(pal.muted)
					})
					return
				}
				for _, entry := range entries {
					ui.Column(c).Gap(6).Padding(0, 0, 16, 0).
						BorderWidth(0, 0, 1, 0).BorderColor(pal.border).
						Children(func() {
							ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
								ui.Text(c, entry.Timestamp.Format("01-02 15:04")).FontSize(11).TextColor(pal.muted)
								if entry.App != "" {
									ui.Text(c, entry.App).FontSize(11).TextColor(pal.muted.Alpha(0.7))
								}
								ui.Spacer(c)
								ui.Text(c, fmt.Sprintf("%d 句 · %dms", len(entry.Sentences), entry.ElapsedMS)).
									FontSize(11).TextColor(pal.muted.Alpha(0.7))
							})
							for _, s := range entry.Sentences {
								ui.Text(c, s.EN).Font(fontSerif).FontSize(13).TextColor(pal.text).Selectable()
								ui.Text(c, s.ZH).FontSize(12).TextColor(pal.muted).Selectable()
							}
						})
				}
			})
	})
}

// statsView counts what the user translated.
func (a *app) statsView(c *ui.Context, pal palette) {
	s := a.stats
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 10).Gap(16).MaxWidth(900).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				ui.Text(c, "统计").FontSize(16).FontWeight(600).TextColor(pal.text)
				ui.Row(c).Wrap().Gap(12).Children(func() {
					statBox(c, pal, "翻译次数", fmt.Sprint(s.Translations))
					statBox(c, pal, "句子数", fmt.Sprint(s.Sentences))
					statBox(c, pal, "查词次数", fmt.Sprint(s.Words))
					statBox(c, pal, "平均用时", fmt.Sprintf("%dms", s.AvgMS))
				})
				if len(s.ByDay) > 0 {
					ui.Text(c, "最近两周").FontSize(12).FontWeight(600).TextColor(pal.muted)
					maxCount := 1
					for _, d := range s.ByDay {
						if d.Count > maxCount {
							maxCount = d.Count
						}
					}
					for _, d := range s.ByDay {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Text(c, d.Day).FontSize(11).TextColor(pal.muted).Width(80)
							ui.Box(c).Height(8).Radius(4).Background(pal.primary.Alpha(0.65)).
								Width(float32(d.Count) / float32(maxCount) * 260)
							ui.Text(c, fmt.Sprint(d.Count)).FontSize(11).TextColor(pal.muted)
						})
					}
				}
				if len(s.TopApps) > 0 {
					ui.Text(c, "来源应用").FontSize(12).FontWeight(600).TextColor(pal.muted)
					for _, app := range s.TopApps {
						ui.Row(c).Gap(8).Children(func() {
							ui.Text(c, app.Name).FontSize(12).TextColor(pal.text).Width(160)
							ui.Text(c, fmt.Sprint(app.Count)).FontSize(12).TextColor(pal.muted)
						})
					}
				}
			})
	})
}

func statBox(c *ui.Context, pal palette, title, value string) {
	ui.Column(c).Padding(12, 16).Radius(10).Border(1, pal.border).Background(pal.tertiary).
		Width(150).Children(func() {
		ui.Text(c, title).FontSize(11).TextColor(pal.muted)
		ui.Text(c, value).FontSize(20).FontWeight(600).TextColor(pal.text)
	})
}
