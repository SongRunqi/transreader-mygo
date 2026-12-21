package main

import (
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The Reading tab is a review notebook: the sentences read in a period, one
// card each rather than one block per translation, with the grammar points
// they touch to filter by, the Chinese hidden until the reader has tried, the
// words of the vocabulary marked in the English, and a mark for the sentences
// to come back to.

// The periods the tab shows, as the segmented control lists them.
const (
	readingToday = iota
	readingWeek
	readingAll
)

// readingAllLimit is how many translations the 全部 period reads: the newest,
// as the old list read the newest 50.
const readingAllLimit = 200

// readingState is what the Reading tab shows and how the reader set it up.
// It lives in memory: the marks to review are the only part kept.
type readingState struct {
	period  int
	rows    []translationRow
	lookups int
	vocab   map[string]bool
	marks   map[reviewKey]bool

	// tag is the grammar point the cards are filtered by, a taxonomy key,
	// or "" for all of them.
	tag string
	// showZH turns the hiding of the Chinese off; it is hidden by default,
	// so the reader tries the sentence first.
	showZH bool
	// revealed is the Chinese shown on one card while the rest stay hidden.
	revealed map[reviewKey]bool
	// trees is the cards whose grammar is open.
	trees map[reviewKey]bool
}

// readingCard is one sentence of the period, with what its card shows.
type readingCard struct {
	key  reviewKey
	s    Sentence
	row  *translationRow
	tags []string // taxonomy keys
}

// reloadHistory reads the period the Reading tab shows, with the vocabulary
// and the marks its cards need.
func (a *app) reloadHistory() {
	if a.store == nil {
		return
	}
	r := &a.reading
	r.ensureMaps()
	from, limit := readingRange(r.period, time.Now())
	rows, err := a.store.translationsFiltered(from, time.Time{}, limit, "")
	if err != nil {
		return
	}
	lookups, _ := a.store.countWordLookups(from)
	marks, err := a.store.reviewMarks()
	if err != nil {
		marks = map[reviewKey]bool{}
	}
	vocab := map[string]bool{}
	if a.vocab != nil {
		for _, w := range a.vocab.list() {
			vocab[strings.ToLower(strings.TrimSpace(w.Word))] = true
		}
	}
	a.mu.Lock()
	r.rows, r.lookups, r.marks, r.vocab = rows, lookups, marks, vocab
	a.mu.Unlock()
}

// ensureMaps makes the maps the tab writes to, which are nil until the tab
// is first read or drawn.
func (r *readingState) ensureMaps() {
	if r.revealed == nil {
		r.revealed = map[reviewKey]bool{}
	}
	if r.trees == nil {
		r.trees = map[reviewKey]bool{}
	}
	if r.marks == nil {
		r.marks = map[reviewKey]bool{}
	}
}

// readingRange is where a period starts, zero for all of the history, and
// how many translations it reads, 0 for no limit. A week is the last seven
// days, today among them.
func readingRange(period int, now time.Time) (time.Time, int) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch period {
	case readingToday:
		return today, 0
	case readingWeek:
		return today.AddDate(0, 0, -6), 0
	}
	return time.Time{}, readingAllLimit
}

// readingCards lays the period's translations out as sentences, newest first,
// and counts the grammar points they touch.
func readingCards(rows []translationRow) ([]readingCard, map[string]int) {
	var cards []readingCard
	counts := map[string]int{}
	for i := range rows {
		row := &rows[i]
		for idx, s := range row.Sentences {
			if strings.TrimSpace(s.EN) == "" {
				continue
			}
			tags := sentenceTagKeys(s)
			for _, t := range tags {
				counts[t]++
			}
			cards = append(cards, readingCard{key: reviewKey{row.ID, idx}, s: s, row: row, tags: tags})
		}
	}
	return cards, counts
}

// readingView draws the Reading tab.
func (a *app) readingView(c *ui.Context, pal palette) {
	r := &a.reading
	r.ensureMaps()
	a.mu.Lock()
	rows := r.rows
	a.mu.Unlock()
	cards, counts := readingCards(rows)
	if r.tag != "" && counts[r.tag] == 0 {
		r.tag = ""
	}

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(16, 20, 28, 20).MaxWidth(720).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				a.readingHeader(c, pal)
				if len(cards) == 0 {
					a.readingEmpty(c, pal)
					return
				}
				readingFigures(c, pal, len(cards), len(counts), r.lookups)
				a.readingFilters(c, pal, len(cards), counts)
				marked := false
				for _, card := range cards {
					if r.tag != "" && !containsKey(card.tags, r.tag) {
						continue
					}
					if a.readingCardView(c, pal, card) {
						marked = true
					}
				}
				if marked {
					ui.Text(c, "带虚线的词在你的词库里").FontSize(11.5).TextColor(pal.muted).
						AlignSelf(ui.Center).Margin(16, 0, 0, 0)
				}
			})
	})
}

// readingHeader is the title of the period, its dates and the control that
// picks it.
func (a *app) readingHeader(c *ui.Context, pal palette) {
	r := &a.reading
	now := time.Now()
	title, sub := "今天读到的", chineseDate(now)
	switch r.period {
	case readingWeek:
		title = "近 7 天读到的"
		sub = chineseDate(now.AddDate(0, 0, -6)) + " – " + chineseDate(now)
	case readingAll:
		title, sub = "读过的句子", fmt.Sprintf("最近 %d 次翻译", readingAllLimit)
	}
	ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(pal.text)
		ui.Text(c, sub).FontSize(12).TextColor(pal.muted)
		ui.Spacer(c)
		if pillSegmented(c, pal, &r.period, 190, "今天", "近 7 天", "全部").Changed() {
			a.reloadHistory()
		}
	})
}

// readingEmpty is what a period with nothing read says.
func (a *app) readingEmpty(c *ui.Context, pal palette) {
	title := "今天还没有翻译"
	switch a.reading.period {
	case readingWeek:
		title = "这 7 天还没有翻译"
	case readingAll:
		title = "暂无阅读记录"
	}
	ui.Column(c).Padding(60, 20).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Icon(c, iconJournal).FontSize(48).TextColor(pal.muted.Alpha(0.3))
		ui.Text(c, title).FontSize(16).TextColor(pal.muted)
		ui.Text(c, "翻译过的句子会出现在这里，可以遮住中文自己读一遍").FontSize(13).TextColor(pal.muted)
	})
}

// readingFigures are the three counts of the period.
func readingFigures(c *ui.Context, pal palette, sentences, points, lookups int) {
	figures := []struct {
		n     int
		label string
	}{{sentences, "个句子"}, {points, "个语法点"}, {lookups, "次查词"}}
	ui.Row(c).Gap(10).Margin(12, 0, 0, 0).Children(func() {
		for _, f := range figures {
			ui.Column(c).Grow(1).Basis(0).Padding(11, 14).Radius(10).Background(pal.tertiary).
				Children(func() {
					ui.Text(c, fmt.Sprint(f.n)).FontSize(22).FontWeight(600).TextColor(pal.text)
					ui.Text(c, f.label).FontSize(11.5).TextColor(pal.muted).Margin(1, 0, 0, 0)
				})
		}
	})
}

// readingFilters are the grammar points to filter by, the most common first,
// and the switch that hides the Chinese.
func (a *app) readingFilters(c *ui.Context, pal palette, total int, counts map[string]int) {
	r := &a.reading
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if counts[keys[i]] != counts[keys[j]] {
			return counts[keys[i]] > counts[keys[j]]
		}
		return keys[i] < keys[j]
	})
	ui.Row(c).Gap(12).AlignItems(ui.Start).Margin(16, 0, 0, 0).Children(func() {
		ui.Row(c).Wrap().Gap(6).Grow(1).Shrink(1).Children(func() {
			if filterChip(c, pal, "全部", total, r.tag == "") {
				r.tag = ""
			}
			for _, k := range keys {
				if filterChip(c, pal, tagLabel(k), counts[k], r.tag == k) {
					r.tag = k
				}
			}
		})
		ui.Row(c).Gap(7).AlignItems(ui.Center).Shrink(0).Padding(3, 0).Children(func() {
			ui.Text(c, "遮住中文").FontSize(12).TextColor(pal.muted)
			hide := !r.showZH
			if ui.Switch(c, &hide).Label("遮住中文").Changed() {
				r.showZH = !hide
				r.revealed = map[reviewKey]bool{}
			}
		})
	})
}

// filterChip is one grammar point to filter by, reporting a click.
func filterChip(c *ui.Context, pal palette, label string, n int, on bool) bool {
	el := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(3, 10).Radius(999).
		Border(1, pal.border).Cursor(ui.CursorPointer).Label(fmt.Sprintf("%s %d", label, n))
	color := pal.muted
	if on {
		el.Background(pal.text).BorderColor(pal.text)
		color = pal.bg
	} else if el.Hovered() {
		color = pal.text
	}
	el.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(color).SingleLine()
		ui.Text(c, fmt.Sprint(n)).FontSize(12).TextColor(color.Alpha(0.6)).SingleLine()
	})
	return el.Clicked()
}

// readingCardView draws one sentence and reports whether its English marks a
// word of the vocabulary.
func (a *app) readingCardView(c *ui.Context, pal palette, card readingCard) bool {
	r := &a.reading
	k := card.key
	spans, marked := readingSpans(pal, card.s.EN, r.vocab)

	ui.Column(c).Margin(12, 0, 0, 0).Padding(14, 16, 12, 16).Radius(12).
		Border(1, pal.border).Background(pal.bg).Key(fmt.Sprintf("rc-%d-%d", k.ID, k.Idx)).
		Children(func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				for _, t := range card.tags {
					ui.Text(c, tagLabel(t)).FontSize(11).TextColor(pal.muted).
						Padding(1, 7).Radius(4).Background(pal.secondaryBtn).SingleLine()
				}
				ui.Spacer(c)
				if reviewButton(c, pal, r.marks[k]) {
					a.toggleReviewMark(k)
				}
			})
			ui.RichText(c, spans...).Font(fontSerif).FontSize(16.5).LineHeight(1.6).
				TextColor(pal.text).Selectable().Margin(8, 0, 0, 0)

			if strings.TrimSpace(card.s.ZH) != "" {
				if !r.showZH && !r.revealed[k] {
					cover := ui.Row(c).Gap(6).AlignItems(ui.Center).Margin(8, 0, 0, 0).Padding(7, 10).
						Radius(8).Border(1, pal.border).BorderStyle(ui.BorderDashed).
						Cursor(ui.CursorPointer).Label("显示译文")
					if cover.Hovered() {
						cover.Background(pal.text.Alpha(0.03))
					}
					cover.Children(func() {
						ui.Icon(c, lineIconEye).FontSize(13).TextColor(pal.muted)
						ui.Text(c, "先自己想一想，点一下看译文").FontSize(12.5).TextColor(pal.muted)
					})
					if cover.Clicked() {
						r.revealed[k] = true
					}
				} else {
					ui.Text(c, card.s.ZH).FontSize(14).LineHeight(1.65).
						TextColor(pal.text.Alpha(0.75)).Selectable().Margin(6, 0, 0, 0)
				}
			}

			open := r.trees[k]
			ui.Row(c).Gap(8).AlignItems(ui.Center).Margin(10, 0, 0, 0).Children(func() {
				ui.Text(c, readingWhere(card.row, time.Now())).FontSize(11.5).TextColor(pal.muted).
					Shrink(1).SingleLine()
				ui.Spacer(c)
				if grammarToggle(c, pal, open) {
					r.trees[k] = !open
				}
			})
			if open {
				ui.Column(c).Margin(6, 0, 0, 0).Padding(2, 0, 0, 0).
					BorderWidth(1, 0, 0, 0).BorderColor(pal.border).
					Children(func() {
						a.readingGrammar(c, pal, card)
					})
			}
		})
	return marked
}

// readingSpans is the English of a card, with the words of the vocabulary
// underlined in dots.
func readingSpans(pal palette, en string, vocab map[string]bool) ([]ui.Span, bool) {
	var spans []ui.Span
	marked := false
	var plain strings.Builder
	flush := func() {
		if plain.Len() > 0 {
			spans = append(spans, ui.Span{Text: plain.String()})
			plain.Reset()
		}
	}
	for _, tok := range splitKeepSpaces(en) {
		if vocab[strings.ToLower(cleanWord(tok))] && cleanWord(tok) != "" {
			flush()
			spans = append(spans, ui.Span{
				Text: tok, DottedUnderline: true,
				DecorationColor: pal.star, DecorationThickness: 2, UnderlineOffset: 4,
			})
			marked = true
			continue
		}
		plain.WriteString(tok)
	}
	flush()
	return spans, marked
}

// splitKeepSpaces cuts text into words and the runs of space between them,
// so that joining the pieces gives the text back.
func splitKeepSpaces(s string) []string {
	var out []string
	start, space := 0, false
	for i, r := range s {
		isSpace := r == ' ' || r == '\t' || r == '\n'
		if i > start && isSpace != space {
			out = append(out, s[start:i])
			start = i
		}
		space = isSpace
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// readingWhere is where and when a sentence was read: the site, or the app
// when it came from no page, and the time, with the day when it was not today.
func readingWhere(row *translationRow, now time.Time) string {
	where := row.App
	if u, err := url.Parse(row.URL); err == nil && u.Host != "" {
		where = strings.TrimPrefix(u.Host, "www.")
	}
	when := row.At.Format("15:04")
	y, m, d := now.Date()
	if ry, rm, rd := row.At.Date(); ry != y || rm != m || rd != d {
		when = row.At.Format("01-02 15:04")
	}
	if where == "" {
		return when
	}
	return where + " · " + when
}

// reviewButton is the mark that keeps a sentence to come back to, reporting
// a click.
func reviewButton(c *ui.Context, pal palette, on bool) bool {
	icon, color, label, tip := iconStar, pal.muted, "复习", "标记为要复习"
	if on {
		icon, color, label, tip = iconStarFill, pal.star, "要复习", "已标记，点击取消"
	}
	el := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(3, 6).Radius(6).
		Cursor(ui.CursorPointer).Tooltip(tip).Label(tip)
	if el.Hovered() {
		el.Background(pal.text.Alpha(0.06))
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(color)
		ui.Text(c, label).FontSize(12).TextColor(color).SingleLine()
	})
	return el.Clicked()
}

// grammarToggle opens and closes a card's grammar, reporting a click.
func grammarToggle(c *ui.Context, pal palette, open bool) bool {
	icon, label := iconChevronRight, "展开语法结构"
	if open {
		icon, label = iconChevronDown, "收起语法结构"
	}
	el := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(3, 6).Radius(6).
		Cursor(ui.CursorPointer).Label(label).Shrink(0)
	color := pal.muted
	if el.Hovered() {
		el.Background(pal.text.Alpha(0.06))
		color = pal.text
	}
	el.Children(func() {
		ui.Text(c, "语法结构").FontSize(12).TextColor(color).SingleLine()
		ui.Icon(c, icon).FontSize(10).TextColor(color)
	})
	return el.Clicked()
}

// readingGrammar is what was saved with a sentence: its structure and tense,
// the grammar tree as the result cards draw it, the tip and the questions
// asked about it.
func (a *app) readingGrammar(c *ui.Context, pal palette, card readingCard) {
	s := card.s
	metaTags(c, pal, &s)
	// The tree's pieces ask about themselves only in a result card, where
	// the sentence they belong to is being drawn; here they are read only.
	a.drawItem, a.drawSentence = nil, nil
	fold := a.treeFoldTop
	a.treeFoldTop = false
	a.treeBlock(c, pal, s.Analysis.Chunks, fmt.Sprintf("rv%d-%d", card.key.ID, card.key.Idx), 0)
	a.treeFoldTop = fold
	tipBox(c, pal, s.Tip)
	for _, ex := range s.Explanations {
		ui.Column(c).Gap(3).Margin(8, 0, 0, 0).Padding(8, 11).Radius(8).Border(1, pal.border).
			Children(func() {
				spans := []ui.Span{{Text: "追问  ", Weight: 600, Color: pal.primary}}
				if sel := strings.TrimSpace(ex.Selected); sel != "" {
					spans = append(spans, ui.Span{Text: "“" + sel + "”  ", Font: fontSerif, Color: pal.muted})
				}
				spans = append(spans, ui.Span{Text: ex.Question, Color: pal.text})
				ui.RichText(c, spans...).FontSize(12).LineHeight(1.6)
				if strings.TrimSpace(ex.Answer) != "" {
					ui.Text(c, ex.Answer).FontSize(12).LineHeight(1.65).TextColor(pal.muted).Selectable()
				}
			})
	}
}

// toggleReviewMark marks a sentence to review, or lets the mark go.
func (a *app) toggleReviewMark(k reviewKey) {
	r := &a.reading
	if a.store == nil {
		return
	}
	on := !r.marks[k]
	if err := a.store.setReviewMark(k, on, time.Now()); err != nil {
		a.setStatus("标记失败：" + err.Error())
		return
	}
	r.ensureMaps()
	if on {
		r.marks[k] = true
	} else {
		delete(r.marks, k)
	}
}

// chineseDate is a day as the tab names it: 12月21日 周一.
func chineseDate(t time.Time) string {
	week := []string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}
	return fmt.Sprintf("%d月%d日 %s", int(t.Month()), t.Day(), week[t.Weekday()])
}
