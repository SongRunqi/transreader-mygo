package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// statsView shows what the reader read in a period: a line of counts with the
// sentences of each day, the grammar points their sentences held, their own
// sentences for the point picked, and the words they looked up more than once.
func (a *app) statsView(c *ui.Context, pal palette) {
	a.mu.Lock()
	st := a.stats
	a.mu.Unlock()
	// sub is the secondary text: muted, but dark enough to read at 11–12px.
	sub := pal.text.Alpha(0.62)

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 20).Gap(14).MaxWidth(900).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				ui.Row(c).AlignItems(ui.Center).Children(func() {
					ui.Text(c, "统计").FontSize(16).FontWeight(600).TextColor(pal.text)
					ui.Spacer(c)
					rng := st.rng
					if pillSegmented(c, pal, &rng, 220, statsRangeLabels...).Changed() {
						a.mu.Lock()
						a.stats.rng = rng
						a.stats.pick, a.stats.page = 0, 0
						a.mu.Unlock()
						a.reloadStats()
					}
				})
				d := st.data
				if d == nil {
					ui.Text(c, "正在统计…").FontSize(13).TextColor(sub).Margin(40, 0, 0, 0).AlignSelf(ui.Center)
					return
				}
				if d.Translations == 0 {
					ui.Column(c).Padding(60, 20).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconChart).FontSize(48).TextColor(pal.muted.Alpha(0.3))
						ui.Text(c, "这段时间还没有阅读").FontSize(16).TextColor(sub)
						ui.Text(c, "翻译过的句子会在这里按语法点归类").FontSize(13).TextColor(sub)
					})
					return
				}
				statsTotals(c, pal, sub, d)
				ui.Row(c).Wrap().Gap(12).AlignItems(ui.Start).Children(func() {
					ui.Column(c).Grow(5).Basis(0).MinWidth(320).Children(func() {
						a.statsTags(c, pal, sub, d, st)
					})
					ui.Column(c).Grow(4).Basis(0).MinWidth(280).Gap(12).Children(func() {
						a.statsExamples(c, pal, sub, d, st)
						a.statsWords(c, pal, sub, d)
					})
				})
			})
	})
}

// statsCard is the bordered panel each part of the tab sits in.
func statsCard(c *ui.Context, pal palette) ui.Element {
	return ui.Column(c).Padding(14, 16).Gap(8).Radius(12).Border(1, pal.border)
}

// statsTotals is the line of counts, with a bar for each day's sentences.
func statsTotals(c *ui.Context, pal palette, sub ui.Color, d *statsInsights) {
	ui.Row(c).Padding(12, 16).Gap(22).AlignItems(ui.Center).Radius(10).
		Border(1, pal.border).Background(pal.tertiary).Children(func() {
		for _, t := range []struct {
			n     int
			label string
		}{
			{d.Translations, "次翻译"}, {d.Sentences, "句"}, {d.Lookups, "次查词"}, {d.Saved, "个生词"},
		} {
			ui.Row(c).Gap(5).AlignItems(ui.Baseline).Children(func() {
				ui.Text(c, fmt.Sprint(t.n)).FontSize(18).FontWeight(600).TextColor(pal.text).FontFeatures("tnum")
				ui.Text(c, t.label).FontSize(12).TextColor(sub)
			})
		}
		ui.Spacer(c)
		maxN := 1
		for _, n := range d.Daily {
			if n > maxN {
				maxN = n
			}
		}
		bars := ui.Row(c).Gap(2).AlignItems(ui.End).Height(26)
		bars.Children(func() {
			for i, n := range d.Daily {
				h := float32(n) / float32(maxN) * 26
				color := pal.primary.Alpha(0.4)
				if i == len(d.Daily)-1 {
					color = pal.primary
				}
				ui.Box(c).Width(4).Height(max(h, 2)).Radius(1).Background(color)
			}
		})
		bars.Label(fmt.Sprintf("最近 %d 天每天的句数", len(d.Daily))).
			Tooltip(fmt.Sprintf("最近 %d 天每天的句数，最右边是今天", len(d.Daily)))
	})
}

// statsTags lists the grammar points by how many sentences held them, with
// the share of each tense under them. Clicking one shows its examples.
func (a *app) statsTags(c *ui.Context, pal palette, sub ui.Color, d *statsInsights, st statsState) {
	statsCard(c, pal).Padding(14, 10, 12, 10).Gap(4).Children(func() {
		ui.Row(c).Padding(0, 6, 6, 6).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, "常遇到的语法").FontSize(13).FontWeight(600).TextColor(pal.text)
			ui.Spacer(c)
			ui.Text(c, "按你读过的句子数").FontSize(11).TextColor(sub)
		})
		if len(d.Tags) == 0 {
			ui.Text(c, "这段时间的句子里还没认出语法点").FontSize(12).TextColor(sub).Padding(6)
		}
		maxN := 1
		for _, t := range d.Tags {
			if t.Count > maxN {
				maxN = t.Count
			}
		}
		for i, t := range d.Tags {
			on := i == st.pick
			row := ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(6).Radius(6).Cursor(ui.CursorPointer)
			if on {
				row.Background(pal.accentLight)
			} else if row.Hovered() {
				row.Background(pal.text.Alpha(0.05))
			}
			row.Children(func() {
				weight := 400
				if on {
					weight = 600
				}
				ui.Text(c, t.Label).FontSize(13).FontWeight(weight).TextColor(pal.text).Width(74).SingleLine()
				bar := pal.primary.Alpha(0.45)
				if on {
					bar = pal.primary
				}
				ui.Box(c).Grow(1).Height(6).Radius(3).Background(pal.secondaryBtn).Clip().Children(func() {
					ui.Box(c).Height(6).WidthPercent(float32(t.Count) / float32(maxN) * 100).Background(bar)
				})
				ui.Text(c, fmt.Sprintf("%d 句", t.Count)).FontSize(11).TextColor(sub).Width(44).
					TextAlign(ui.End).FontFeatures("tnum")
				flag, color := tagFlag(pal, t)
				ui.Text(c, flag).FontSize(11).TextColor(color).Width(66).SingleLine()
			})
			row.Label(t.Label).AccessSelected(on)
			if row.Clicked() {
				a.mu.Lock()
				a.stats.pick, a.stats.page = i, 0
				a.mu.Unlock()
				a.refresh()
			}
		}
		if len(d.Tenses) > 0 {
			statsTenses(c, pal, sub, d.Tenses)
		}
	})
}

// tagFlag is the note after a grammar point: a writing mistake outranks a
// question, because it shows the gap more surely.
func tagFlag(pal palette, t statsTag) (string, ui.Color) {
	switch {
	case t.Writing > 0:
		return fmt.Sprintf("写错 %d 次", t.Writing), pal.orange.Mix(pal.text, 0.2)
	case t.Asked > 0:
		return fmt.Sprintf("问过 %d 次", t.Asked), pal.primary
	}
	return "", pal.muted
}

// statsTenses is one bar split by tense, under the grammar points.
func statsTenses(c *ui.Context, pal palette, sub ui.Color, tenses []statsShare) {
	colors := []ui.Color{pal.primary, pal.roleD, pal.orange, pal.muted}
	total := 0
	for _, t := range tenses {
		total += t.Count
	}
	if total == 0 {
		return
	}
	ui.Column(c).Margin(8, 6, 0, 6).Padding(10, 0, 0, 0).Gap(7).BorderWidth(1, 0, 0, 0).BorderColor(pal.border).
		Children(func() {
			ui.Text(c, "时态").FontSize(12).FontWeight(600).TextColor(pal.text)
			ui.Row(c).FillWidth().Height(8).Radius(4).Gap(2).Clip().Children(func() {
				for i, t := range tenses {
					ui.Box(c).Grow(float32(t.Count)).Basis(0).Height(8).Background(colors[min(i, len(colors)-1)])
				}
			})
			ui.Row(c).Wrap().GapX(12).GapY(4).Children(func() {
				for i, t := range tenses {
					ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(8, 8).Radius(2).Background(colors[min(i, len(colors)-1)])
						ui.Text(c, fmt.Sprintf("%s %d%%", t.Label, t.Count*100/total)).FontSize(11).TextColor(sub)
					})
				}
			})
		})
}

// statsExamples shows two of the reader's own sentences for the grammar point
// picked, the part that shows it marked, and a button for the next two.
func (a *app) statsExamples(c *ui.Context, pal palette, sub ui.Color, d *statsInsights, st statsState) {
	if st.pick >= len(d.Tags) {
		return
	}
	t := d.Tags[st.pick]
	statsCard(c, pal).Gap(10).Background(pal.primary.Alpha(0.05)).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, t.Label).FontSize(13).FontWeight(600).TextColor(pal.text)
			ui.Text(c, "你读过的例句").FontSize(12).TextColor(sub)
		})
		if len(t.Examples) == 0 {
			ui.Text(c, "最近的句子里没有找到例句").FontSize(12).TextColor(sub)
			return
		}
		pages := (len(t.Examples) + 1) / 2
		page := st.page % pages
		for _, ex := range t.Examples[page*2 : min(page*2+2, len(t.Examples))] {
			ui.Column(c).Gap(2).Children(func() {
				ui.RichText(c, exampleSpans(pal, ex)...).Font(fontSerif).Selectable()
				if ex.ZH != "" {
					ui.Text(c, ex.ZH).FontSize(12).TextColor(sub).Selectable()
				}
			})
		}
		ui.Row(c).AlignItems(ui.Center).Children(func() {
			ui.Text(c, exampleNote(t)).FontSize(12).TextColor(sub)
			ui.Spacer(c)
			if pages > 1 {
				btn := ui.Row(c).Padding(2, 6).Radius(4).Cursor(ui.CursorPointer)
				if btn.Hovered() {
					btn.Background(pal.text.Alpha(0.06))
				}
				btn.Children(func() {
					ui.Text(c, "换两句").FontSize(12).TextColor(pal.primary)
				})
				btn.Label("换两句例句")
				if btn.Clicked() {
					a.mu.Lock()
					a.stats.page++
					a.mu.Unlock()
					a.refresh()
				}
			}
		})
	})
}

func exampleSpans(pal palette, ex statsExample) []ui.Span {
	const size = 13.5
	spans := []ui.Span{{Text: ex.Before, Size: size, Color: pal.text}}
	if ex.Mark != "" {
		spans = append(spans,
			ui.Span{Text: ex.Mark, Size: size, Color: pal.text, Underline: true,
				DecorationColor: pal.roleD, DecorationThickness: 2, Background: pal.roleD.Alpha(0.12)},
			ui.Span{Text: ex.After, Size: size, Color: pal.text})
	}
	return spans
}

// exampleNote says what the counts show about the reader and the point.
func exampleNote(t statsTag) string {
	var parts []string
	if t.Asked > 0 {
		parts = append(parts, fmt.Sprintf("你问过 %d 次", t.Asked))
	}
	if t.Writing > 0 {
		parts = append(parts, fmt.Sprintf("写作里错过 %d 次", t.Writing))
	}
	if len(parts) == 0 {
		return fmt.Sprintf("读过 %d 句", t.Count)
	}
	return strings.Join(parts, "，")
}

// statsWords lists the words looked up more than once, each with a star that
// keeps it in the vocabulary.
func (a *app) statsWords(c *ui.Context, pal palette, sub ui.Color, d *statsInsights) {
	saved := map[string]bool{}
	for _, w := range a.words {
		saved[strings.ToLower(w.Word)] = true
	}
	statsCard(c, pal).Children(func() {
		ui.Row(c).AlignItems(ui.Baseline).Children(func() {
			ui.Text(c, "反复查的词").FontSize(13).FontWeight(600).TextColor(pal.text)
			ui.Spacer(c)
			ui.Text(c, "查过两次以上").FontSize(11).TextColor(sub)
		})
		if len(d.Words) == 0 {
			ui.Text(c, "这段时间没有查过两次的词").FontSize(12).TextColor(sub)
			return
		}
		for _, w := range d.Words {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, w.Word).Font(fontSerif).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine()
				ui.Text(c, w.ZH).FontSize(12).TextColor(sub).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				ui.Text(c, fmt.Sprintf("%d 次", w.Count)).FontSize(12).TextColor(sub).FontFeatures("tnum")
				isSaved := saved[strings.ToLower(w.Word)]
				starButton(c, pal, isSaved, func() { a.toggleStatsWord(w, isSaved) })
			})
		}
	})
}

// toggleStatsWord keeps a looked-up word in the vocabulary, or lets it go.
func (a *app) toggleStatsWord(w statsWord, saved bool) {
	if a.vocab == nil {
		return
	}
	var err error
	if saved {
		_, err = a.vocab.remove(w.Word)
	} else {
		_, err = a.vocab.add(vocabEntry{Word: w.Word, ZH: w.ZH})
	}
	if err != nil {
		a.setStatus("保存失败：" + err.Error())
	}
	a.reloadVocab()
}

// reloadStats counts the period picked on the Stats tab, away from the UI
// thread: the grammar points come from decoding every sentence it holds.
func (a *app) reloadStats() {
	if a.store == nil {
		return
	}
	a.mu.Lock()
	a.stats.seq++
	seq, rng := a.stats.seq, a.stats.rng
	a.stats.loading = true
	a.mu.Unlock()
	var savedAt []string
	if a.vocab != nil {
		for _, w := range a.vocab.list() {
			savedAt = append(savedAt, w.AddedAt)
		}
	}
	go func() {
		data, err := a.store.insights(rng, time.Now(), savedAt)
		a.mu.Lock()
		if seq == a.stats.seq {
			a.stats.loading = false
			if err == nil {
				a.stats.data = &data
				if a.stats.pick >= len(data.Tags) {
					a.stats.pick, a.stats.page = 0, 0
				}
			}
		}
		a.mu.Unlock()
		a.refresh()
	}()
}
