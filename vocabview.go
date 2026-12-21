package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// The 词库 tab is a two-pane dictionary: the saved words on the left, grouped
// by when they were added, and the chosen word's whole entry on the right,
// with the sentence it was met in. A narrow window shows one pane at a time.

const (
	// vocabListWidth is the width of the word list beside the entry.
	vocabListWidth float32 = 250
	// vocabSplitWidth is the narrowest window that shows both panes.
	vocabSplitWidth float32 = 600
	// vocabUndoFor is how long a removed word can be brought back.
	vocabUndoFor = 6 * time.Second
)

// vocabUIState is what the 词库 tab remembers between frames.
type vocabUIState struct {
	sel       string                   // the chosen word, in lower case
	entryOpen bool                     // a narrow window shows the entry, not the list
	focusSel  bool                     // the keyboard moved the choice: focus its row
	lookups   map[string]lookupSummary // what the history knows of each word
	parsed    map[string]*wordResult   // lookups' results, read once
	undo      *vocabEntry              // the word removed last, until undoAt
	undoAt    time.Time
}

// vocabKey is how words are compared: case and spaces aside.
func vocabKey(word string) string { return strings.ToLower(strings.TrimSpace(word)) }

// reloadVocab reads the word list for the 词库 tab, and what the history
// knows of each word.
func (a *app) reloadVocab() {
	if a.vocab == nil {
		return
	}
	words := a.vocab.list()
	var lookups map[string]lookupSummary
	if a.store != nil {
		lookups, _ = a.store.lookupSummaries()
	}
	a.mu.Lock()
	a.words = words
	if lookups != nil {
		a.vocabUI.lookups = lookups
		a.vocabUI.parsed = nil
	}
	a.mu.Unlock()
	a.refresh()
}

// removeVocab lets a word go, keeping it a few seconds so it can be put back.
func (a *app) removeVocab(word string) {
	if a.vocab == nil {
		return
	}
	var kept *vocabEntry
	key := vocabKey(word)
	a.mu.Lock()
	for i := range a.words {
		if vocabKey(a.words[i].Word) == key {
			w := a.words[i]
			kept = &w
			break
		}
	}
	a.mu.Unlock()
	removed, err := a.vocab.remove(word)
	switch {
	case err != nil:
		a.setStatus("取消收藏失败：" + err.Error())
		return
	case !removed:
		return
	}
	a.mu.Lock()
	a.vocabUI.undo, a.vocabUI.undoAt = kept, time.Now()
	a.mu.Unlock()
	a.setStatus("已取消收藏：" + word)
	a.reloadVocab()
	// Redraw once the offer to undo runs out, so it goes away.
	time.AfterFunc(vocabUndoFor+50*time.Millisecond, a.refresh)
}

// undoRemoveVocab puts the word removed last back, as it was.
func (a *app) undoRemoveVocab() {
	a.mu.Lock()
	w := a.vocabUI.undo
	a.vocabUI.undo = nil
	a.mu.Unlock()
	if w == nil || a.vocab == nil {
		return
	}
	if _, err := a.vocab.add(*w); err != nil {
		a.setStatus("恢复失败：" + err.Error())
		return
	}
	a.mu.Lock()
	a.vocabUI.sel = vocabKey(w.Word)
	a.vocabUI.focusSel = true
	a.mu.Unlock()
	a.setStatus("已放回词库：" + w.Word)
	a.reloadVocab()
}

// vocabMatches reports whether a word fits the search: its spelling, its
// meaning or the sentence it came from.
func vocabMatches(w vocabEntry, query string) bool {
	if query == "" {
		return true
	}
	for _, s := range []string{w.Word, w.ZH, w.Meaning, w.Context} {
		if strings.Contains(strings.ToLower(s), query) {
			return true
		}
	}
	return false
}

// vocabGroup is a run of words added in the same stretch of time.
type vocabGroup struct {
	label string
	words []vocabEntry
}

// groupVocab splits the words, newest first, into 今天, 昨天, 最近 7 天 and
// 更早, leaving out the empty groups. A word with no readable date is 更早.
func groupVocab(words []vocabEntry, now time.Time) []vocabGroup {
	groups := []vocabGroup{{label: "今天"}, {label: "昨天"}, {label: "最近 7 天"}, {label: "更早"}}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, w := range words {
		g := 3
		if at, err := time.ParseInLocation("2006-01-02T15:04:05", w.AddedAt, now.Location()); err == nil {
			day := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, now.Location())
			switch days := int(today.Sub(day).Hours()/24 + 0.5); {
			case days <= 0:
				g = 0
			case days == 1:
				g = 1
			case days <= 7:
				g = 2
			}
		}
		groups[g].words = append(groups[g].words, w)
	}
	out := groups[:0]
	for _, g := range groups {
		if len(g.words) > 0 {
			out = append(out, g)
		}
	}
	return out
}

// vocabDay names the day a word was added or looked up: 今天, 昨天, or the date.
func vocabDay(at time.Time, now time.Time) string {
	y1, m1, d1 := at.Date()
	y2, m2, d2 := now.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return "今天"
	case at.Year() == now.AddDate(0, 0, -1).Year() && at.YearDay() == now.AddDate(0, 0, -1).YearDay():
		return "昨天"
	case y1 == y2:
		return fmt.Sprintf("%d月%d日", m1, d1)
	}
	return fmt.Sprintf("%d年%d月%d日", y1, m1, d1)
}

// vocabResult is the entry the right pane shows: the newest lookup of the
// word when the history has one, else what the word list kept of it.
func (a *app) vocabResult(w vocabEntry) *wordResult {
	key := vocabKey(w.Word)
	a.mu.Lock()
	defer a.mu.Unlock()
	if r, ok := a.vocabUI.parsed[key]; ok {
		return r
	}
	var r *wordResult
	if sum, ok := a.vocabUI.lookups[key]; ok && sum.Raw != "" {
		var looked wordResult
		if json.Unmarshal([]byte(sum.Raw), &looked) == nil && len(looked.Meanings) > 0 && looked.Error == "" {
			looked.Word = w.Word
			r = &looked
		}
	}
	if r == nil {
		r = &wordResult{Word: w.Word, Audio: audioURLFor(w.Word)}
		if w.ZH != "" || w.Meaning != "" {
			m := wordMeaning{Pos: w.Pos, ZH: w.ZH}
			if w.Meaning != "" {
				m.Senses = []wordSense{{Definition: w.Meaning}}
			}
			r.Meanings = []wordMeaning{m}
		}
	}
	if a.vocabUI.parsed == nil {
		a.vocabUI.parsed = map[string]*wordResult{}
	}
	a.vocabUI.parsed[key] = r
	return r
}

// contextSpans marks the saved word in the sentence it was met in. A stem
// match finds it in the form the reader met it in: deprecated, mechanisms.
func contextSpans(ctx, word string, plain, hit ui.Span) []ui.Span {
	lc, w := strings.ToLower(ctx), vocabKey(word)
	i := -1
	if w != "" {
		i = strings.Index(lc, w)
		if i < 0 && len(w) > 3 {
			w = strings.TrimRight(w, "ey")
			i = strings.Index(lc, w)
		}
	}
	if i < 0 {
		plain.Text = ctx
		return []ui.Span{plain}
	}
	j := i + len(w)
	for j < len(ctx) && (ctx[j] >= 'a' && ctx[j] <= 'z' || ctx[j] >= 'A' && ctx[j] <= 'Z') {
		j++
	}
	before, mid, after := plain, hit, plain
	before.Text, mid.Text, after.Text = ctx[:i], ctx[i:j], ctx[j:]
	return []ui.Span{before, mid, after}
}

// vocabSub is the color of the list's second line and the entry's notes: the
// muted grey taken toward the text, so small type stays readable (about 5:1
// on the paper, where muted is 3.5:1).
func vocabSub(pal palette) ui.Color { return pal.muted.Mix(pal.text, 0.3) }

// vocabView draws the 词库 tab.
func (a *app) vocabView(c *ui.Context, pal palette) {
	query := strings.ToLower(strings.TrimSpace(a.search))
	shown := make([]vocabEntry, 0, len(a.words))
	for _, w := range a.words {
		if vocabMatches(w, query) {
			shown = append(shown, w)
		}
	}
	now := time.Now()
	groups := groupVocab(shown, now)
	// The list goes in the order the groups draw it, for the arrow keys.
	order := make([]vocabEntry, 0, len(shown))
	for _, g := range groups {
		order = append(order, g.words...)
	}
	selIdx := -1
	for i, w := range order {
		if vocabKey(w.Word) == a.vocabUI.sel {
			selIdx = i
			break
		}
	}
	if selIdx < 0 && len(order) > 0 {
		selIdx = 0
		a.vocabUI.sel = vocabKey(order[0].Word)
	}

	width, _ := c.Size()
	split := width >= vocabSplitWidth
	if !split && a.vocabUI.entryOpen && selIdx >= 0 {
		ui.Column(c).Grow(1).Children(func() {
			a.vocabEntryPane(c, pal, order[selIdx], now, true)
			a.vocabUndoBar(c, pal)
		})
		return
	}
	ui.Column(c).Grow(1).Children(func() {
		ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			list := ui.Column(c).Shrink(0).Background(pal.tertiary)
			if split {
				list.Width(vocabListWidth).BorderWidth(0, 1, 0, 0).BorderColor(pal.border)
			} else {
				list.Grow(1)
			}
			list.Children(func() {
				a.vocabListPane(c, pal, groups, order, selIdx, split)
			})
			if split {
				ui.Column(c).Grow(1).Shrink(1).Children(func() {
					if selIdx >= 0 {
						a.vocabEntryPane(c, pal, order[selIdx], now, false)
					} else if len(a.words) > 0 {
						ui.Column(c).Grow(1).Center().Children(func() {
							ui.Text(c, "没有找到匹配的词").FontSize(13).TextColor(vocabSub(pal))
						})
					}
				})
			}
		})
		a.vocabUndoBar(c, pal)
	})
}

// vocabListPane is the search field and the grouped words.
func (a *app) vocabListPane(c *ui.Context, pal palette, groups []vocabGroup, order []vocabEntry, selIdx int, split bool) {
	sub := vocabSub(pal)
	ui.Column(c).Padding(12, 12, 6, 12).Gap(8).Children(func() {
		ui.Row(c).AlignItems(ui.Baseline).Gap(6).Children(func() {
			ui.Text(c, "词库").FontSize(15).FontWeight(600).TextColor(pal.text)
			ui.Text(c, fmt.Sprintf("%d 个", len(a.words))).FontSize(12).TextColor(sub)
		})
		ui.TextInput(c, &a.search).Placeholder("搜索单词、释义、原句…").FillWidth()
	})
	if len(a.words) == 0 {
		ui.Column(c).Grow(1).Padding(40, 16).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, iconJournal).FontSize(40).TextColor(pal.muted.Alpha(0.3))
			ui.Text(c, "词库为空").FontSize(15).TextColor(sub)
			ui.Text(c, "双击翻译结果中的英文单词可查词并添加").FontSize(12).TextColor(sub).TextAlign(ui.Center)
		})
		return
	}
	if len(order) == 0 && !split {
		ui.Column(c).Grow(1).Padding(40, 16).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "没有找到匹配的词").FontSize(13).TextColor(sub)
		})
		return
	}

	ui.Scroll(c).Grow(1).Children(func() {
		list := ui.Column(c).Padding(0, 6, 10, 6)
		list.Children(func() {
			for _, g := range groups {
				ui.Text(c, fmt.Sprintf("%s · %d", g.label, len(g.words))).
					FontSize(11).FontWeight(600).TextColor(sub).Padding(10, 8, 3, 8)
				for _, w := range g.words {
					a.vocabListRow(c, pal, w, split)
				}
			}
		})
		// The arrow keys move the choice while the list has the focus; space
		// says the word and delete lets it go.
		move := func(to int) {
			if to >= 0 && to < len(order) {
				a.vocabUI.sel = vocabKey(order[to].Word)
				a.vocabUI.focusSel = true
				a.refresh()
			}
		}
		switch {
		case list.Shortcut(0, ui.KeyDown):
			move(selIdx + 1)
		case list.Shortcut(0, ui.KeyUp):
			move(selIdx - 1)
		case selIdx >= 0 && list.Shortcut(0, ui.KeySpace):
			a.pronounce(*a.vocabResult(order[selIdx]))
		case selIdx >= 0 && (list.Shortcut(0, ui.KeyBackspace) || list.Shortcut(0, ui.KeyDelete)):
			a.removeSelectedVocab(order, selIdx)
		case !split && selIdx >= 0 && list.Shortcut(0, ui.KeyEnter):
			a.vocabUI.entryOpen = true
			a.refresh()
		}
	})
	if split {
		ui.Row(c).Gap(10).Padding(8, 12).BorderWidth(1, 0, 0, 0).BorderColor(pal.border).Children(func() {
			for _, k := range [][2]string{{"↑↓", "切换"}, {"空格", "发音"}, {"⌫", "移出"}} {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
					ui.Text(c, k[0]).FontSize(10.5).TextColor(sub).Padding(0, 4).Radius(4).
						Border(1, pal.border).Background(pal.bg)
					ui.Text(c, k[1]).FontSize(11).TextColor(sub)
				})
			}
		})
	}
}

// vocabListRow is one word of the list: the word and its Chinese meaning.
func (a *app) vocabListRow(c *ui.Context, pal palette, w vocabEntry, split bool) {
	key := vocabKey(w.Word)
	selected := key == a.vocabUI.sel
	row := ui.Row(c).AlignItems(ui.Baseline).Gap(8).Padding(6, 8).Radius(6).
		Focusable().Cursor(ui.CursorPointer).Label(w.Word)
	switch {
	case selected && split:
		row.Background(pal.accentLight)
	case row.Hovered():
		row.Background(pal.text.Alpha(0.05))
	}
	color := pal.text
	if selected && split {
		color = pal.primary
	}
	row.Children(func() {
		ui.Text(c, w.Word).Font(fontSerif).FontSize(14).FontWeight(600).TextColor(color).Shrink(0)
		if zh := plainText(w.ZH); zh != "" {
			ui.Text(c, zh).FontSize(12).TextColor(vocabSub(pal)).SingleLine().Grow(1).Shrink(1)
		}
	})
	if selected && a.vocabUI.focusSel {
		a.vocabUI.focusSel = false
		row.Focus()
	}
	if row.Clicked() {
		a.vocabUI.sel = key
		if !split {
			a.vocabUI.entryOpen = true
		}
		a.refresh()
	}
}

// removeSelectedVocab lets the chosen word go and chooses the next one.
func (a *app) removeSelectedVocab(order []vocabEntry, i int) {
	next := ""
	if i+1 < len(order) {
		next = order[i+1].Word
	} else if i > 0 {
		next = order[i-1].Word
	}
	a.vocabUI.sel = vocabKey(next)
	a.vocabUI.focusSel = next != ""
	a.removeVocab(order[i].Word)
}

// vocabEntryPane is the chosen word's whole entry and where it was met.
func (a *app) vocabEntryPane(c *ui.Context, pal palette, w vocabEntry, now time.Time, back bool) {
	sub := vocabSub(pal)
	res := a.vocabResult(w)
	a.mu.Lock()
	sum, looked := a.vocabUI.lookups[vocabKey(w.Word)]
	a.mu.Unlock()
	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(20, 28, 28, 28).MaxWidth(640).Children(func() {
			if back {
				b := ui.Row(c).Gap(4).AlignItems(ui.Center).Padding(2, 4).Margin(0, 0, 10, -4).Radius(4).
					Cursor(ui.CursorPointer).Label("返回词库").AlignSelf(ui.Start)
				if b.Hovered() {
					b.Background(pal.text.Alpha(0.05))
				}
				b.Children(func() {
					ui.Text(c, "‹ 词库").FontSize(12).TextColor(sub)
				})
				if b.Clicked() {
					a.vocabUI.entryOpen = false
					a.vocabUI.focusSel = true
					a.refresh()
				}
			}
			a.wordEntry(c, pal, res, w.Context, false)

			if ctx := plainText(w.Context); ctx != "" {
				ui.Text(c, "在哪儿遇到的").FontSize(11).FontWeight(600).TextColor(sub).Margin(22, 0, 6, 0)
				ui.Column(c).Padding(12, 14).Radius(8).Background(pal.tertiary).Border(1, pal.border).
					Children(func() {
						plain := ui.Span{Font: fontSerif, Size: 14, Color: pal.text}
						hit := plain
						hit.Weight, hit.Background = 600, pal.primary.Alpha(0.14)
						ui.RichText(c, contextSpans(ctx, w.Word, plain, hit)...).LineHeight(1.6).Selectable()
						a.vocabMeta(c, sub, w, sum, looked, now)
					})
			} else {
				ui.Row(c).Margin(18, 0, 0, 0).Children(func() {
					a.vocabMeta(c, sub, w, sum, looked, now)
				})
			}
		})
	})
}

// vocabMeta is the line under the sentence: where it was looked up, how
// often, and when the word was kept.
func (a *app) vocabMeta(c *ui.Context, sub ui.Color, w vocabEntry, sum lookupSummary, looked bool, now time.Time) {
	var parts []string
	if looked {
		parts = append(parts, sum.App, fmt.Sprintf("查过 %d 次", sum.Count))
	}
	if at, err := time.ParseInLocation("2006-01-02T15:04:05", w.AddedAt, now.Location()); err == nil {
		parts = append(parts, vocabDay(at, now)+"加入")
	}
	if line := joinNonEmpty(parts...); line != "" {
		ui.Text(c, line).FontSize(11.5).TextColor(sub).Margin(8, 0, 0, 0)
	}
}

// vocabUndoBar offers to put back the word removed last, for a few seconds.
func (a *app) vocabUndoBar(c *ui.Context, pal palette) {
	a.mu.Lock()
	w, at := a.vocabUI.undo, a.vocabUI.undoAt
	a.mu.Unlock()
	if w == nil || time.Since(at) > vocabUndoFor {
		return
	}
	ui.Row(c).Absolute().Bottom(18).Left(0).Right(0).Justify(ui.Center).Children(func() {
		ui.Row(c).Gap(14).AlignItems(ui.Center).Padding(7, 10, 7, 14).Radius(8).Background(pal.text).
			Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.18)).Children(func() {
			ui.RichText(c,
				ui.Span{Text: "已移出 ", Size: 12.5, Color: pal.bg},
				ui.Span{Text: w.Word, Font: fontSerif, Size: 12.5, Weight: 600, Color: pal.bg},
			)
			undo := ui.Row(c).Padding(2, 4).Radius(4).Cursor(ui.CursorPointer).Label("撤销移出")
			if undo.Hovered() {
				undo.Background(pal.bg.Alpha(0.15))
			}
			undo.Children(func() {
				ui.Text(c, "撤销").FontSize(12.5).FontWeight(600).TextColor(pal.bg)
			})
			if undo.Clicked() {
				a.undoRemoveVocab()
			}
		})
	})
}
