package main

import (
	"strings"
	"unicode"
)

// The card lists a selection's sentences before the model has written them
// back, so it has to guess where the selection's sentences end. The guess can
// be wrong — "Dr. Smith" looks like two sentences — and the model's own list
// of sentences is the one that counts. So the guess only ever covers what the
// model has not reached: what the finished sentences cover is taken off the
// selection first, the sentence being written grows over as many guessed
// sentences as its English already runs into, and once the translation is
// done nothing guessed is left on the card.

// cardRowPlan is what the card shows for the sentences the model has not
// finished: the English of the one being written, and the selection's
// sentences after it, each waiting for its Chinese.
type cardRowPlan struct {
	streamEN string   // the sentence being written, in the selection's words
	pending  []string // the sentences after it, not reached yet
}

// planCardRows works out the rows after the finished sentences. doneEN is the
// English of each finished sentence; streamEN is the English written so far
// of the one in progress, with streaming telling whether there is one.
func planCardRows(sel string, doneEN []string, streamEN string, streaming bool) cardRowPlan {
	words := strings.Fields(sel)
	cur := 0
	for _, en := range doneEN {
		cur = coverWords(words, cur, en)
	}
	rest := words[cur:]
	spans := sentenceSpans(rest)
	if !streaming {
		return cardRowPlan{pending: joinSpans(rest, spans)}
	}
	// The sentence being written takes the guessed sentences its English
	// has run into, and at least the first.
	k := 0
	if reached := coverWords(rest, 0, streamEN); reached > 0 {
		for k < len(spans)-1 && spans[k][1] < reached {
			k++
		}
	}
	plan := cardRowPlan{pending: joinSpans(rest, spans[min(k+1, len(spans)):])}
	if len(spans) > 0 {
		plan.streamEN = strings.Join(rest[spans[0][0]:spans[k][1]], " ")
	}
	return plan
}

// cardRowCount is how many sentences a translation shows as it stands, and
// which of them is being written, counted from 1.
func cardRowCount(sel string, parts []*cardPart) (current, total int) {
	var doneEN []string
	streamEN, streaming := "", false
	for _, part := range parts {
		if part.done {
			doneEN = append(doneEN, part.s.EN)
		} else {
			streamEN, streaming = part.s.EN, true
		}
	}
	plan := planCardRows(sel, doneEN, streamEN, streaming)
	total = len(doneEN) + len(plan.pending)
	if streaming {
		total++
	}
	return min(len(doneEN)+1, total), total
}

// coverWords moves cur past the words of en in words, the selection's words
// from cur on. Words compare by their letters and digits alone, so the
// model's quotes and dashes do not matter, and a word the model left out or
// changed is stepped over.
func coverWords(words []string, cur int, en string) int {
	for _, w := range strings.Fields(en) {
		n := wordKey(w)
		if n == "" {
			continue
		}
		for j := cur; j < len(words) && j < cur+4; j++ {
			if wordKey(words[j]) == n {
				cur = j + 1
				break
			}
		}
	}
	return cur
}

// wordKey is a word's letters and digits, in lower case.
func wordKey(w string) string {
	var b strings.Builder
	for _, r := range w {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// cardAbbrevs are words that end in a full stop without ending a sentence.
var cardAbbrevs = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "sr": true, "jr": true,
	"st": true, "mt": true, "vs": true, "etc": true, "no": true, "fig": true, "figs": true,
	"vol": true, "ch": true, "approx": true, "dept": true, "inc": true, "ltd": true, "co": true,
	"jan": true, "feb": true, "mar": true, "apr": true, "jun": true, "jul": true, "aug": true,
	"sep": true, "sept": true, "oct": true, "nov": true, "dec": true,
}

// sentenceSpans cuts words into sentences, as [start, end) ranges of word
// indexes. A sentence ends at a word ending in . ? or ! — after any closing
// quote or bracket — when the next word starts like a sentence, and a full
// stop after a title, an initial or an abbreviation like e.g. ends none.
func sentenceSpans(words []string) [][2]int {
	var spans [][2]int
	start := 0
	for i, w := range words {
		if i+1 < len(words) && !endsSentence(w, words[i+1]) {
			continue
		}
		spans = append(spans, [2]int{start, i + 1})
		start = i + 1
	}
	return spans
}

func endsSentence(w, next string) bool {
	core := strings.TrimRight(w, `"')]}’”»`)
	if core == "" {
		return false
	}
	switch core[len(core)-1] {
	case '?', '!':
	case '.':
		base := strings.TrimSuffix(core, ".")
		base = strings.TrimLeft(base, `"'([{‘“«`)
		if strings.Contains(base, ".") || cardAbbrevs[strings.ToLower(base)] {
			return false // e.g. U.S. Dr.
		}
		if r := []rune(base); len(r) == 1 && unicode.IsUpper(r[0]) {
			return false // an initial: J. Smith
		}
	default:
		return false
	}
	first := strings.TrimLeft(next, `"'([{‘“«`)
	if first == "" {
		return true
	}
	r := []rune(first)[0]
	return unicode.IsUpper(r) || unicode.IsDigit(r) || !unicode.IsLetter(r)
}

func joinSpans(words []string, spans [][2]int) []string {
	out := make([]string, 0, len(spans))
	for _, sp := range spans {
		out = append(out, strings.Join(words[sp[0]:sp[1]], " "))
	}
	return out
}
