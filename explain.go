package main

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// explainState is the small panel that answers a question about the part of a
// sentence the reader selected. It lives in memory only: the answer is kept
// when the reader asks for it, with the sentence it explains.
type explainState struct {
	Open     bool
	Item     *item
	Sentence *Sentence
	Index    int

	Selected string
	Question string
	Answer   string
	Loading  bool
	Err      string
	Saved    bool
	// Card is a question asked in the result card, which answers in place.
	Card bool
}

// explainPrompt explains a selection in the sentence it sits in.
const explainPrompt = `你是英文阅读教练。用户正在读一个英文句子，选中了其中一小段，想知道它是什么、为什么这么说。
用简洁的中文回答：这段在句中的成分和语法作用、字面意思、以及在整句里怎么理解。不要复述整句，不要输出 JSON，200 字以内。`

// openExplain starts a question about a selection.
func (a *app) openExplain(it *item, s *Sentence, index int, selected string) {
	selected = strings.TrimSpace(selected)
	if selected == "" {
		return
	}
	a.mu.Lock()
	a.explain = &explainState{
		Open:     true,
		Item:     it,
		Sentence: s,
		Index:    index,
		Selected: selected,
		Question: "解释「" + truncate(selected, 80) + "」",
		Card:     a.drawingCard,
	}
	a.mu.Unlock()
	a.refresh()
}

// closeExplain hides the panel and forgets the conversation.
func (a *app) closeExplain() {
	a.mu.Lock()
	if a.explain != nil {
		a.explain.Open = false
	}
	a.mu.Unlock()
	a.refresh()
}

// askExplain sends the question about the selection and streams the answer in.
func (a *app) askExplain() {
	a.mu.Lock()
	e := a.explain
	if e == nil || e.Loading || e.Sentence == nil {
		a.mu.Unlock()
		return
	}
	if a.client == nil {
		e.Err = "还没有设置 AI 服务商"
		a.mu.Unlock()
		a.refresh()
		return
	}
	e.Loading = true
	e.Err = ""
	e.Answer = ""
	question := strings.TrimSpace(e.Question)
	selected := e.Selected
	sentence := e.Sentence.EN
	a.mu.Unlock()
	a.refresh()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), a.cfg.Timeout())
		defer cancel()

		user := "句子：" + sentence + "\n选中片段：" + selected + "\n问题：" + question
		var answer strings.Builder
		err := a.client.stream(ctx, a.cfg, explainPrompt, user, 0.3, func(delta string) {
			answer.WriteString(delta)
			a.mu.Lock()
			if a.explain == e {
				a.explain.Answer = answer.String()
			}
			a.mu.Unlock()
			a.refresh()
		})

		a.mu.Lock()
		if a.explain == e {
			e.Loading = false
			if err != nil {
				e.Err = err.Error()
			} else if strings.TrimSpace(e.Answer) == "" {
				e.Err = "没有返回内容"
			}
		}
		a.mu.Unlock()
		a.refresh()
	}()
}

// saveExplain keeps the answer with the sentence, in the history.
func (a *app) saveExplain() {
	a.mu.Lock()
	e := a.explain
	if e == nil || e.Sentence == nil || strings.TrimSpace(e.Answer) == "" {
		a.mu.Unlock()
		return
	}
	entry := Explanation{
		Selected: e.Selected,
		Question: e.Question,
		Answer:   e.Answer,
		At:       time.Now().Format("2006-01-02 15:04"),
	}
	e.Sentence.Explanations = append(e.Sentence.Explanations, entry)
	e.Saved = true
	it := e.Item
	store := a.store
	sentences := it.Sentences
	id := it.historyID
	a.mu.Unlock()

	if store != nil && id != 0 {
		if err := store.updateSentences(id, sentences); err != nil {
			log.Printf("explain: saving to the history failed: %v", err)
			a.setStatus("解释已加到卡片，但写入历史失败")
			a.refresh()
			return
		}
	}
	a.setStatus("解释已保存到这条记录")
	a.refresh()
}

// explainPanel draws the small panel under the sentence it answers about.
func (a *app) explainPanel(c *ui.Context, pal palette, anchor ui.Element) {
	a.mu.Lock()
	e := a.explain
	a.mu.Unlock()
	if e == nil || e.Card {
		return
	}

	open := e.Open
	ui.Popover(c, anchor, &open, func() {
		ui.Column(c).Width(340).Padding(12).Gap(8).
			Radius(12).Background(pal.bg).Border(1, pal.border).
			Shadow(0, 10, 28, 0, ui.RGBA(0, 0, 0, 0.18)).
			Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, "问 AI").FontSize(12).FontWeight(600).TextColor(pal.text).Grow(1)
					if ui.Button(c, "关闭").Clicked() {
						a.closeExplain()
					}
				})

				ui.Text(c, "选中："+truncate(e.Selected, 60)).
					FontSize(11).TextColor(pal.muted).LineHeight(1.4)

				input := ui.TextInput(c, &e.Question).FontSize(12)
				if input.Submitted() {
					a.askExplain()
				}

				ui.Row(c).Gap(6).Justify(ui.End).Children(func() {
					if e.Answer != "" && !e.Saved {
						if ui.Button(c, "保存到记录").Clicked() {
							a.saveExplain()
						}
					}
					if e.Saved {
						ui.Text(c, "已保存").FontSize(11).TextColor(pal.roleV)
					}
					if e.Loading {
						ui.Spinner(c).Size(12, 12)
					} else if ui.PrimaryButton(c, "发送").Clicked() {
						a.askExplain()
					}
				})

				if e.Err != "" {
					ui.Text(c, e.Err).FontSize(11).TextColor(pal.orange)
				}
				if e.Answer != "" {
					ui.Column(c).MaxHeight(220).Children(func() {
						ui.Scroll(c).MaxHeight(220).Children(func() {
							ui.Text(c, e.Answer).FontSize(12).LineHeight(1.6).
								TextColor(pal.text).Selectable()
						})
					})
				}
			})
	})
	if !open {
		a.closeExplain()
	}
}
