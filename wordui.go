package main

import (
	"fmt"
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

const (
	// popupInset is the padding of the popup's head and text.
	popupInset float32 = 14
	// scrollbarWidth keeps the text clear of the popup's scroll bar, which sits
	// at the panel's edge.
	scrollbarWidth float32 = 10
)

// glossSizes are the type sizes of a word entry: the card's, or the popup's
// when compact.
type glossSizes struct {
	word, phon, pos, zh, def, ex, gutter float32
}

var (
	wordCardSizes = glossSizes{word: 25, phon: 11, pos: 12, zh: 13.5, def: 11.5, ex: 12, gutter: 30}
	wordPopSizes  = glossSizes{word: 19, phon: 10, pos: 11, zh: 12.5, def: 10.5, ex: 11, gutter: 26}
)

// examplesShown reports whether the reader opened a word's examples.
func (a *app) examplesShown(word string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.examplesOpen[strings.ToLower(strings.TrimSpace(word))]
}

// toggleExamples folds a word's examples away, or opens them.
func (a *app) toggleExamples(word string) {
	key := strings.ToLower(strings.TrimSpace(word))
	a.mu.Lock()
	if a.examplesOpen == nil {
		a.examplesOpen = map[string]bool{}
	}
	a.examplesOpen[key] = !a.examplesOpen[key]
	a.mu.Unlock()
	a.refresh()
}

// shortPos names a part of speech the way a dictionary's margin does, so the
// Collins tags (N-COUNT, V-T) and the model's own (n.) read alike.
func shortPos(pos string) string {
	p := strings.ToLower(strings.TrimSpace(pos))
	p = strings.TrimSuffix(p, ".")
	switch {
	case p == "":
		return ""
	case strings.HasPrefix(p, "n"):
		return "n."
	case strings.HasPrefix(p, "v"):
		return "v."
	case strings.HasPrefix(p, "adj"):
		return "adj."
	case strings.HasPrefix(p, "adv"):
		return "adv."
	case strings.HasPrefix(p, "prep"):
		return "prep."
	case strings.HasPrefix(p, "conj"):
		return "conj."
	case strings.HasPrefix(p, "pron"):
		return "pron."
	case strings.HasPrefix(p, "phr"), strings.Contains(p, "phrase"):
		return "phr."
	case strings.HasPrefix(p, "abbr"), strings.Contains(p, "abbreviation"):
		return "abbr."
	}
	return strings.TrimSuffix(strings.TrimSpace(pos), ".")
}

// wordEntry draws a word as a dictionary page does: the part of speech in the
// margin, the Chinese meaning as the line, the English definition after it,
// and examples hung under a dot. compact fits it in the popup, scrolling every
// sense under a fixed head rather than leaving some out.
func (a *app) wordEntry(c *ui.Context, pal palette, w *wordResult, contextText string, compact bool) {
	s := wordCardSizes
	if compact {
		s = wordPopSizes
	}
	if compact {
		// The popup must fit beside the word it hangs from, so its meanings
		// scroll under the head rather than growing past the window. The scroll
		// runs to the panel's edge, where its bar sits over padding instead of
		// the text or the gutter.
		a.wordEntryHeader(c, pal, w, contextText, s, popupInset)
		ui.Scroll(c).ScrollbarInsets(6, 2, 6, 0).
			MaxHeight(a.popupMaxHeight(c) - 58).Children(func() {
			ui.Column(c).Padding(0, popupInset+scrollbarWidth, 0, popupInset).Children(func() {
				a.wordEntryBody(c, pal, w, s, true)
			})
		})
		return
	}
	a.wordEntryHeader(c, pal, w, contextText, s, 0)
	a.wordEntryBody(c, pal, w, s, false)
}

// wordEntryHeader is the word, its phonetics and the two marks that act on it.
func (a *app) wordEntryHeader(c *ui.Context, pal palette, w *wordResult, contextText string, s glossSizes, padX float32) {
	saved := a.isSaved(w.Word)
	ui.Row(c).AlignItems(ui.Center).Gap(9).Padding(0, padX, 0, padX).Children(func() {
		ui.Text(c, w.Word).Font(fontSerif).FontSize(s.word).FontWeight(600).TextColor(pal.text)
		if w.Phonetic != "" {
			ui.Text(c, plainText(w.Phonetic)).FontSize(s.phon).TextColor(pal.muted)
		}
		ui.Spacer(c)
		if iconButton(c, pal, iconVolume, "播放发音", pal.muted) {
			a.pronounce(*w)
		}
		starButton(c, pal, saved, func() { a.toggleVocab(w, contextText) })
	})
}

// wordEntryBody draws the meanings, their examples, and — on the card — the
// synonyms and source beneath them.
func (a *app) wordEntryBody(c *ui.Context, pal palette, w *wordResult, s glossSizes, compact bool) {
	examplesOpen := a.examplesShown(w.Word)
	exampleCount := 0
	for _, m := range w.Meanings {
		for _, sense := range m.Senses {
			for _, ex := range sense.Examples {
				if ex.EN != "" {
					exampleCount++
				}
			}
		}
	}

	line := func(pos, zh, def string, examples []wordExample) {
		ui.Row(c).AlignItems(ui.Baseline).Gap(8).Margin(9, 0, 0, 0).Children(func() {
			if pos != "" {
				ui.Text(c, pos).Font(fontSerif).Italic().FontSize(s.pos).TextColor(pal.muted).Width(s.gutter)
			} else {
				ui.Box(c).Width(s.gutter)
			}
			ui.Column(c).Grow(1).Children(func() {
				zh, def = plainText(zh), plainText(def)
				if compact {
					if r := []rune(zh); len(r) > 40 {
						zh = string(r[:40]) + "…"
					}
				}
				var spans []ui.Span
				switch {
				case zh != "" && def != "":
					spans = []ui.Span{
						{Text: zh, Size: s.zh, Color: pal.text},
						{Text: "  —  ", Size: s.def, Color: pal.muted.Alpha(0.5)},
						{Text: def, Size: s.def, Color: pal.muted},
					}
				case zh != "":
					spans = []ui.Span{{Text: zh, Size: s.zh, Color: pal.text}}
				case def != "":
					spans = []ui.Span{{Text: def, Size: s.def, Color: pal.muted}}
				}
				if len(spans) > 0 {
					ui.RichText(c, spans...).LineHeight(1.55).Selectable()
				}
				if !examplesOpen {
					return
				}
				for _, ex := range examples {
					if ex.EN == "" {
						continue
					}
					ui.Row(c).AlignItems(ui.Baseline).Gap(4).Margin(5, 0, 0, 0).Children(func() {
						ui.Text(c, "·").FontSize(s.ex).TextColor(pal.muted.Alpha(0.5))
						exSpans := []ui.Span{{Text: plainText(ex.EN), Font: fontSerif, Size: s.ex, Color: pal.text}}
						if ex.ZH != "" {
							exSpans = append(exSpans, ui.Span{Text: "　" + plainText(ex.ZH), Size: s.ex - 1, Color: pal.muted})
						}
						ui.RichText(c, exSpans...).Grow(1).LineHeight(1.55).Selectable()
					})
				}
			})
		})
	}

	zhShown := map[string]string{}
	for _, m := range w.Meanings {
		pos := shortPos(m.Pos)
		if len(m.Senses) == 0 {
			line(pos, m.ZH, "", nil)
			continue
		}
		for i, sense := range m.Senses {
			p, zh := "", ""
			if i == 0 {
				p = pos
				// Youdao gives one translation line per part of speech, which the
				// Collins groups repeat; a different translation still shows.
				if m.ZH != "" && m.ZH != zhShown[pos] {
					zh, zhShown[pos] = m.ZH, m.ZH
				}
			}
			line(p, zh, sense.Definition, sense.Examples)
		}
	}

	if exampleCount > 0 {
		icon, label := iconChevronRight, fmt.Sprintf("例句 %d", exampleCount)
		if examplesOpen {
			icon, label = iconChevronDown, fmt.Sprintf("收起例句 %d", exampleCount)
		}
		row := ui.Row(c).AlignItems(ui.Center).Gap(4).Margin(10, 0, 0, 0).
			Padding(2, 3).Radius(4).Cursor(ui.CursorPointer).Label(label)
		if row.Hovered() {
			row.Background(pal.text.Alpha(0.05))
		}
		row.Children(func() {
			ui.Icon(c, icon).FontSize(9).TextColor(pal.muted)
			ui.Text(c, label).FontSize(10.5).TextColor(pal.muted)
		})
		if row.Clicked() {
			a.toggleExamples(w.Word)
		}
	}

	if compact {
		return
	}
	if len(w.Synonyms) > 0 || len(w.RelWords) > 0 || w.Source != "" {
		ui.Row(c).AlignItems(ui.Baseline).Gap(10).Wrap().Margin(13, 0, 0, 0).Children(func() {
			if len(w.Synonyms) > 0 {
				ui.Text(c, "近义").FontSize(10.5).TextColor(pal.muted.Alpha(0.7))
				ui.Text(c, strings.Join(firstN(w.Synonyms, 6), " · ")).FontSize(11.5).TextColor(pal.muted)
			}
			if len(w.RelWords) > 0 {
				ui.Text(c, "相关").FontSize(10.5).TextColor(pal.muted.Alpha(0.7))
				ui.Text(c, strings.Join(firstN(w.RelWords, 6), " · ")).FontSize(11.5).TextColor(pal.muted)
			}
			ui.Spacer(c)
			if name := map[string]string{"youdao": "有道词典", "ai": "AI"}[w.Source]; name != "" {
				ui.Text(c, name).FontSize(10).TextColor(pal.muted.Alpha(0.55))
			}
		})
	}
}
