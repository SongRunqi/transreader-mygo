package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The card follows the web UI's grammar analysis card: the sentence first, its
// translation, the structure and tense tags, the grammar tree and the tip. The
// tree is inline text — a role label, English and Chinese flowing together —
// so it wraps the way the page's spans did.

// cardPart is a sentence on the window: the one being streamed, or a finished
// one. Its card keeps its place in the tree as it completes, so nothing is
// rebuilt and the view does not flicker.
type cardPart struct {
	s    Sentence
	done bool
}

// sentenceCard draws one sentence: its text as it streams, or as clickable
// words once finished, with the tags, the tree and the tip around it.
func (a *app) sentenceCard(c *ui.Context, pal palette, it *item, part *cardPart, index int) {
	path := fmt.Sprintf("i%d-s%d", index, index)
	s := &part.s

	// The pieces of the tree ask about themselves when double-clicked, which
	// needs the sentence they belong to while they are drawn.
	a.drawItem, a.drawSentence, a.drawIndex = it, s, index

	card := ui.Column(c).Margin(0, 0, 2, 0).Padding(14, 12).
		Radius(12).Border(1, pal.border).Background(pal.tertiary).
		Shadow(0, 2, 8, 0, pal.shadow)

	// The sentence is drawn word by word from the first character on, so that
	// nothing is redrawn differently when it finishes: the page switched from
	// one run of text to clickable words there, and the change showed.
	sentence := func() {
		if s.EN != "" {
			a.sentenceEN(c, pal, it, s, index)
		}
	}
	zh := func() {
		if s.ZH != "" {
			sentenceZH(c, pal, s.ZH)
		}
	}
	tree := func() { a.treeBlock(c, pal, s.Analysis.Chunks, path, 0) }

	translateOnly := a.translateOnly()
	card.Children(func() {
		sentence()
		zh()
		if translateOnly {
			return
		}
		metaTags(c, pal, s)
		tree()
		tipBox(c, pal, tipWithDoubt(s))
	})

	// A question about a phrase picked while the sentence still streams
	// answers at once, as it does once it is done.
	a.explainPanel(c, pal, card)
	if !part.done {
		return
	}

	// Text selected in the card is a pick like dragging across words: the bar
	// beside the card offers what to do with it. One the reader let go stays
	// let go while the same text is still selected.
	selected := selectedText(card)
	a.mu.Lock()
	sel := a.selection
	if sel != nil && sel.Card {
		sel = nil // the card shows its own pick
	}
	if selected == "" && a.dismissedSel.sentence == s {
		a.dismissedSel = dismissedText{}
	}
	dismissed := a.dismissedSel.sentence == s && a.dismissedSel.text == selected
	explaining := a.explain != nil && a.explain.Open && a.explain.Sentence == s && a.explain.Selected == selected
	a.mu.Unlock()
	if selected != "" && !dismissed && !explaining && (sel == nil || sel.Text != selected) {
		a.selectPhrase(it, s, index, -1, -1, selected)
		sel = a.currentSelection()
	}
	if sel != nil && sel.Sentence == s && sel.From < 0 {
		a.selectionBar(c, pal, card, sel)
	}
}

// sentenceEN draws the English sentence word by word: each word lights up
// under the pointer and looks itself up when clicked, as the page's words did.
// Dragging across words picks them out, and a bar beside them offers what to
// do with the phrase.
func (a *app) sentenceEN(c *ui.Context, pal palette, it *item, s *Sentence, index int) {
	tokens := wordTokens(s.EN)
	boxes := make([]ui.Rect, len(tokens))
	pressed := false
	ptrX, ptrY := float32(0), float32(0)

	// The words keep the metrics of the sentence as it streamed — one run of
	// text at 15pt with 1.75 lines — so that nothing moves when it becomes
	// clickable: the space between words is the font's, and the lines are the
	// same distance apart.
	sel := a.currentSelection()
	if sel != nil && sel.Card {
		sel = nil // the card shows its own pick
	}
	spaceWidth, lineHeight, textHeight := wordMetrics(c)
	padY := (lineHeight - textHeight) / 2
	first := true

	ui.Row(c).Wrap().GapX(0).GapY(0).AlignItems(ui.Baseline).Margin(10, 0, 4, 0).
		Children(func() {
			for i, token := range tokens {
				if token.word {
					w := ui.Text(c, token.text).Font(fontSerif).FontSize(15).
						TextColor(pal.text).Radius(3)
					w.Margin(padY, 0, padY, 0)
					if !first {
						w.MarginStart(spaceWidth)
					}
					first = false
					boxes[i] = w.Bounds()
					if w.Pressed() {
						pressed = true
					}
					// The word the press started on follows the pointer, and
					// knows where it let go.
					if w.Pressed() || (a.wordDrag.active && i == a.wordDrag.from) {
						px, py, _ := w.PointerPosition()
						ptrX, ptrY = boxes[i].X+px, boxes[i].Y+py
					}
					if a.wordDrag.lights(s, false, i) || sel.covers(s, i) {
						w.Background(pal.primary.Alpha(0.18))
					} else if w.Hovered() {
						w.Background(pal.primary).TextColor(ui.Hex("#FFFFFF"))
						w.Cursor(ui.CursorPointer)
					}
					if word := cleanWord(token.text); word != "" {
						if w.Clicked() {
							// The page showed a word where it was clicked.
							a.openWordPopup(word, it, index, i, it.SourceApp, it.SourceURL)
						}
						a.wordPopup(c, pal, w, word, s.EN, it, index, i)
					}
					// The bar hangs from the last word picked, beside the
					// phrase rather than over the rest of the card.
					if sel.covers(s, i) && i == sel.To {
						a.selectionBar(c, pal, w, sel)
					}
					continue
				}
				ui.Text(c, token.text).Font(fontSerif).FontSize(15).
					TextColor(pal.text).Margin(0, 3, 0, 0)
			}
		})

	hovered := -1
	for i, b := range boxes {
		if b.W > 0 && b.Contains(ptrX, ptrY) {
			hovered = i
			break
		}
	}
	a.trackWordDrag(it, s, index, tokens, pressed, hovered)
}

// selectedText is what the reader selected inside an element, as one string.
func selectedText(el ui.Element) string {
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		runes := []rune(part.Text)
		start, end := part.Start, part.End
		if start < 0 || end > len(runes) || start >= end {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		b.WriteString(string(runes[start:end]))
	}
	return strings.TrimSpace(b.String())
}

// wordTokens splits a sentence into words and the spaces and punctuation
// between them, so each word is an element of its own.
type wordToken struct {
	text string
	word bool
}

func wordTokens(s string) []wordToken {
	out := make([]wordToken, 0, len(s)/5)
	for _, chunk := range strings.Fields(s) {
		hasLetter := false
		for _, r := range chunk {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				hasLetter = true
				break
			}
		}
		out = append(out, wordToken{text: chunk, word: hasLetter})
	}
	return out
}

// cleanWord is a token without the punctuation around it.
func cleanWord(s string) string {
	return strings.Trim(s, ".,;:!?\"()[]{}'\u2018\u2019\u201c\u201d ")
}

func sentenceZH(c *ui.Context, pal palette, zh string) {
	ui.Text(c, zh).FontSize(14).LineHeight(1.75).TextColor(pal.muted)
}

// metaTags draws the structure and tense pills under the sentence, and a
// 可能不准 pill when the model said it is unsure of its analysis.
func metaTags(c *ui.Context, pal palette, s *Sentence) {
	tense := shownTense(s.Tense)
	if s.Structure == "" && tense == "" && s.Uncertain == "" {
		return
	}
	ui.Row(c).Wrap().Gap(6).Margin(8, 0, 14, 0).Children(func() {
		if s.Structure != "" {
			ui.Text(c, s.Structure).FontSize(11).TextColor(pal.muted).
				Padding(2, 10).Radius(4).Background(pal.secondaryBtn)
		}
		if tense != "" {
			ui.Text(c, tense).FontSize(11).TextColor(pal.tense).
				Padding(2, 10).Radius(4).Background(pal.secondaryBtn)
		}
		doubtPill(c, pal, s, 10)
	})
}

// shownTense is the tense pill's text: none for a sentence with no tense,
// which the prompts write as 无（祈使句） or 无（非完整句）, since the
// structure pill beside it already says what kind of sentence it is.
func shownTense(tense string) string {
	t := strings.TrimSpace(tense)
	if t == "无" || strings.HasPrefix(t, "无（") || strings.HasPrefix(t, "无(") {
		return ""
	}
	return t
}

// doubtPill is the 可能不准 mark of a sentence the model was unsure of.
func doubtPill(c *ui.Context, pal palette, s *Sentence, padX float32) {
	if strings.TrimSpace(s.Uncertain) == "" {
		return
	}
	ui.Text(c, "可能不准").FontSize(11).TextColor(pal.orange).
		Padding(2, padX).Radius(4).Background(pal.orange.Alpha(0.12))
}

// tipWithDoubt is the tip with what the model was unsure of after it, so the
// reader sees why the sentence is marked.
func tipWithDoubt(s *Sentence) string {
	doubt := strings.TrimSpace(s.Uncertain)
	if doubt == "" {
		return s.Tip
	}
	if strings.TrimSpace(s.Tip) == "" {
		return "拿不准：" + doubt
	}
	return s.Tip + "\n拿不准：" + doubt
}

// tipBox is the grammar tip, edged in the predicate's green as the page had it.
func tipBox(c *ui.Context, pal palette, tip string) {
	if strings.TrimSpace(tip) == "" {
		return
	}
	ui.Row(c).Gap(8).AlignItems(ui.Start).Margin(8, 0, 4, 0).
		Padding(8, 12).Radius(10).Border(1.5, pal.roleV).
		Children(func() {
			ui.Icon(c, iconInfoCircle).FontSize(12).TextColor(pal.roleV.Alpha(0.7)).Margin(2, 0, 0, 0)
			ui.Text(c, tip).FontSize(12).LineHeight(1.65).TextColor(pal.muted).Grow(1)
		})
}

// treeBlock draws the grammar tree when the sentence has chunks.
func (a *app) treeBlock(c *ui.Context, pal palette, chunks []Chunk, path string, depth int) {
	if len(chunks) == 0 {
		return
	}
	ui.Column(c).Gap(0).Margin(10, 0, 0, 0).Children(func() {
		a.renderTree(c, pal, chunks, path, depth)
	})
}

// renderTree draws a list of chunks: each is a line of inline text, and the
// top-level ones are separated by a hairline, as the page separated them.
func (a *app) renderTree(c *ui.Context, pal palette, chunks []Chunk, path string, depth int) {
	// Punctuation-only chunks belong to the node before them.
	type node struct {
		chunk Chunk
		extra string
	}
	nodes := make([]node, 0, len(chunks))
	for _, ch := range chunks {
		if len(ch.Children) == 0 && isPunctOnly(ch.EN) && len(nodes) > 0 {
			nodes[len(nodes)-1].extra += ch.EN
			continue
		}
		nodes = append(nodes, node{chunk: ch})
	}

	for i, n := range nodes {
		ch := n.chunk
		key := fmt.Sprintf("%s/%d", path, i)
		top := depth == 0 && i > 0

		if len(ch.Children) > 0 {
			if isParallelGroup(ch) {
				a.parallelInline(c, pal, ch, key, depth, top)
			} else {
				a.branch(c, pal, ch, key, depth, top, n.extra)
			}
			continue
		}
		a.leaf(c, pal, ch, depth, top, n.extra)
	}
}

// treeLine is the height of one line of the tree. The role label, the
// toggle and the text all take it, so they sit on one centre line.
const treeLine = 20.0

// nodeSpans builds the inline text of a node: its role label, the English and
// the Chinese, each in the size and color the page gave it. A parallel
// group's parts still draw this way, inline, as one wrapping line.
func nodeSpans(pal palette, ch Chunk, depth int, extra string) []ui.Span {
	spans := make([]ui.Span, 0, 4)
	if tag := roleSpan(pal, ch.Role, depth); tag != nil {
		spans = append(spans, *tag)
	}
	return append(spans, textSpans(pal, ch, depth, extra)...)
}

// textSpans is a node's English and Chinese, without its role.
func textSpans(pal palette, ch Chunk, depth int, extra string) []ui.Span {
	size, weight := nodeTextSize(depth)
	spans := make([]ui.Span, 0, 3)
	if ch.EN != "" {
		spans = append(spans,
			ui.Span{Text: ch.EN + extra, Size: size, Weight: weight, Color: pal.text},
			ui.Span{Text: " ", Size: size})
	} else if extra != "" {
		spans = append(spans, ui.Span{Text: extra, Size: size, Color: pal.text})
	}
	if ch.ZH != "" {
		spans = append(spans, ui.Span{Text: ch.ZH, Size: 11, Weight: 500, Color: pal.muted.Alpha(0.74)})
	}
	return spans
}

// nodeTextSize is the English's size and weight at a depth of the tree.
func nodeTextSize(depth int) (float32, int) {
	if depth == 0 {
		return 13, 500
	}
	return 12, 0
}

// roleSpan is the tinted pill of a top-level role, or the gray hint below it.
func roleSpan(pal palette, role string, depth int) *ui.Span {
	if role == "" {
		return nil
	}
	if depth == 0 {
		col, _ := pal.roleColor(role)
		return &ui.Span{
			Text: role, Size: 10, Weight: 500, Color: col,
			Background: col.Alpha(0.15), Radius: 3, PaddingX: 6, PaddingY: 1,
		}
	}
	return &ui.Span{Text: "(" + role + ") ", Size: 10, Color: pal.muted.Alpha(0.6)}
}

// roleLabel draws a node's role as an element of its own, a line tall, so
// it centres on the text beside it: the tinted pill at the top level, the
// gray hint below it.
func roleLabel(c *ui.Context, pal palette, role string, depth int) {
	if role == "" {
		return
	}
	if depth == 0 {
		col, _ := pal.roleColor(role)
		ui.Text(c, role).FontSize(10).FontWeight(500).LineHeight(treeLine/10).
			TextColor(col).Background(col.Alpha(0.15)).Radius(3).Padding(0, 6).Shrink(0)
		return
	}
	ui.Text(c, "("+role+")").FontSize(10).LineHeight(treeLine / 10).
		TextColor(pal.muted.Alpha(0.6)).Shrink(0)
}

// nodeText is a node's English and Chinese, wrapping in what is left of its
// row, on lines as tall as the role's.
func nodeText(c *ui.Context, pal palette, ch Chunk, depth int, extra string) {
	spans := textSpans(pal, ch, depth, extra)
	if len(spans) == 0 {
		return
	}
	size, _ := nodeTextSize(depth)
	ui.RichText(c, spans...).FontSize(size).LineHeight(treeLine / size).Grow(1).Shrink(1)
}

// treeRow is the row of one node: its role, then what follows it, centred
// on one line.
func treeRow(c *ui.Context, depth int, top bool) ui.Element {
	row := ui.Row(c).AlignItems(ui.Center).Gap(6).Radius(4)
	if depth == 0 {
		row.Padding(2, 2)
	} else {
		row.Padding(1, 2)
	}
	if top {
		row.Padding(3, 2, 0, 2).
			BorderWidth(1, 0, 0, 0).
			BorderColor(ui.RGBA(128, 128, 128, 0.05))
	}
	return row
}

// leaf draws a chunk without children as one row: its role, then its
// English and Chinese.
func (a *app) leaf(c *ui.Context, pal palette, ch Chunk, depth int, top bool, extra string) {
	row := treeRow(c, depth, top)
	row.Children(func() {
		roleLabel(c, pal, ch.Role, depth)
		nodeText(c, pal, ch, depth, extra)
	})
	// A piece of the tree explains itself on a double click, which is how a
	// phrase of the sentence is asked about without dragging over it.
	if a.drawSentence != nil {
		row.ContextMenu(func(m *ui.Menu) {
			if m.Item("问 AI：解释这段").Chosen() {
				a.explainChunk(ch, extra)
			}
		})
		if row.DoubleClicked() {
			a.explainChunk(ch, extra)
		}
	}
}

// branch is a chunk with children: a header row that opens and closes it,
// with the toggle right after the role so the roles start in line.
func (a *app) branch(c *ui.Context, pal palette, ch Chunk, key string, depth int, top bool, extra string) {
	expanded := depth < 2 && !(a.treeFoldTop && depth == 0)
	if v, ok := a.collapsed[key]; ok {
		expanded = !v
	}

	ui.Column(c).Children(func() {
		header := treeRow(c, depth, top).Cursor(ui.CursorPointer)
		header.Children(func() {
			roleLabel(c, pal, ch.Role, depth)
			ui.Text(c, map[bool]string{true: "▼", false: "▶"}[expanded]).
				FontSize(9).LineHeight(treeLine / 9).
				TextColor(pal.muted.Alpha(0.5)).Shrink(0)
			// Closed, the header also says what it stands for, as the page
			// showed it.
			if !expanded {
				folded := ch
				if a.treeFoldTop && ch.EN == "" && ch.ZH != "" {
					// The card folds its parts from the start: the meaning is
					// all such a line says, so it reads as text, not a hint.
					ui.Text(c, ch.ZH).FontSize(12).LineHeight(treeLine / 12).
						TextColor(pal.muted).Grow(1).Shrink(1)
				} else {
					nodeText(c, pal, folded, depth, extra)
				}
			}
		})
		label := "展开" + ch.Role
		if expanded {
			label = "收起" + ch.Role
		}
		header.Label(label)
		if header.Clicked() {
			a.collapsed[key] = expanded
		}

		if expanded {
			rule := ui.RGBA(128, 128, 128, 0.10)
			if depth == 0 {
				if col, ok := pal.roleColor(ch.Role); ok {
					rule = col.Alpha(0.4)
				}
			}
			ui.Column(c).MarginStart(4).PaddingStart(10).
				BorderWidth(0, 0, 0, 1.5).BorderColor(rule).
				Children(func() {
					a.renderTree(c, pal, ch.Children, key, depth+1)
				})
		}
	})
}

// parallelInline lays a parallel group out as inline text, its parts wrapping
// as they did on the page.
func (a *app) parallelInline(c *ui.Context, pal palette, ch Chunk, key string, depth int, top bool) {
	ui.Column(c).Children(func() {
		treeRow(c, depth, top).Children(func() {
			roleLabel(c, pal, ch.Role, depth)
		})
		rule := ui.RGBA(128, 128, 128, 0.10)
		if depth == 0 {
			if col, ok := pal.roleColor(ch.Role); ok {
				rule = col.Alpha(0.4)
			}
		}
		ui.Row(c).Wrap().AlignItems(ui.Center).Gap(6).
			MarginStart(14).PaddingStart(10).PaddingY(1).
			BorderWidth(0, 0, 0, 1.5).BorderColor(rule).
			Children(func() {
				for i, child := range ch.Children {
					if isConjunction(child) {
						ui.Text(c, child.EN).FontSize(11).LineHeight(treeLine / 11).
							TextColor(pal.muted.Alpha(0.5))
						continue
					}
					size, _ := nodeTextSize(depth + 1)
					ui.RichText(c, nodeSpans(pal, child, depth+1, "")...).
						FontSize(size).LineHeight(treeLine / size).
						Key(fmt.Sprintf("%s/p%d", key, i))
				}
			})
	})
}

// explainChunk opens the panel about a piece of the tree.
func (a *app) explainChunk(ch Chunk, extra string) {
	text := strings.TrimSpace(ch.EN + extra)
	if text == "" {
		text = strings.TrimSpace(ch.Role)
	}
	if text == "" || a.drawSentence == nil {
		return
	}
	a.openExplain(a.drawItem, a.drawSentence, a.drawIndex, text)
}

// isPunctOnly reports whether a chunk holds nothing but punctuation.
func isPunctOnly(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	for _, r := range s {
		if strings.ContainsRune(".,;:!?…—–-\"'()[]{}、，。；：！？（）【】“”‘’", r) {
			continue
		}
		return false
	}
	return true
}

func isConjunction(ch Chunk) bool { return strings.Contains(ch.Role, "连词") }

// isParallelGroup reports whether a branch is a parallel structure: it holds a
// conjunction beside an item whose role says it is one of the parallel parts.
func isParallelGroup(ch Chunk) bool {
	hasConj, hasPart := false, false
	for _, child := range ch.Children {
		if isConjunction(child) {
			hasConj = true
		}
		if strings.Contains(child.Role, "并列") && !strings.Contains(child.Role, "连词") {
			if len(child.Children) == 0 {
				hasPart = true
			}
		}
	}
	return hasConj && hasPart
}

// wordMetrics measures what a word of the sentence takes: the width of the
// space between words, and the height of a line as the sentence streams it.
func wordMetrics(c *ui.Context) (space, line, text float32) {
	// The room a space takes is what "A A" has more of than "AA".
	wide, _ := c.MeasureText(0, ui.Span{Text: "A A", Font: fontSerif, Size: 15})
	narrow, _ := c.MeasureText(0, ui.Span{Text: "AA", Font: fontSerif, Size: 15})
	space = wide - narrow
	_, text = c.MeasureText(0, ui.Span{Text: "Ag", Font: fontSerif, Size: 15})
	// LineHeight(1.75) sets the distance between lines to 1.75 times the size.
	return space, 15 * 1.75, text
}
