package main

import (
	"sort"
	"strings"
	"time"
)

// statsRangeLabels are the periods the Stats tab counts, in the order of its
// segmented control.
var statsRangeLabels = []string{"近 7 天", "近 30 天", "全部"}

// statsState is the Stats tab: the period picked, what was counted for it, and
// which grammar point the reader opened.
type statsState struct {
	rng     int
	data    *statsInsights
	loading bool
	seq     int // the newest count asked for, so an older one finishing late is dropped
	pick    int // the grammar point whose examples show
	page    int // which pair of its examples shows
}

// statsInsights is what the Stats tab shows for one period: what was read,
// the grammar it held, and the words looked up more than once.
type statsInsights struct {
	Translations int
	Sentences    int
	Lookups      int
	Saved        int
	// Daily is the sentences translated each day, oldest first, ending today.
	Daily  []int
	Tags   []statsTag
	Tenses []statsShare
	Words  []statsWord
}

// statsTag is one grammar point: how many sentences held it, how often the
// reader asked about it or got it wrong in writing, and sentences of theirs
// that show it.
type statsTag struct {
	Key      string
	Label    string
	Count    int
	Asked    int
	Writing  int
	Examples []statsExample
}

// statsExample is one of the reader's sentences, split around the part that
// shows the grammar point. Mark is empty when that part could not be found.
type statsExample struct {
	Before, Mark, After string
	ZH                  string
}

type statsShare struct {
	Label string
	Count int
}

type statsWord struct {
	Word  string
	ZH    string
	Count int
}

const (
	statsTagLimit     = 8
	statsWordLimit    = 5
	statsExampleLimit = 6
	// statsExampleRows is how many of the newest translations the examples
	// are taken from, so the whole history is not decoded twice.
	statsExampleRows = 400
)

// statsPeriod is where a period starts and how many days its daily bars show.
// "全部" starts at the zero time, and shows the last 30 days.
func statsPeriod(rng int, now time.Time) (from time.Time, days int) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch rng {
	case 0:
		return today.AddDate(0, 0, -6), 7
	case 1:
		return today.AddDate(0, 0, -29), 30
	}
	return time.Time{}, 30
}

// insights counts one period for the Stats tab. savedAt are the times the
// words in the vocabulary were added, as the vocabulary file writes them.
func (h *history) insights(rng int, now time.Time, savedAt []string) (statsInsights, error) {
	var out statsInsights
	from, days := statsPeriod(rng, now)
	to := now.Add(time.Minute)
	if from.IsZero() {
		// No upper bound for 全部: rows the Python version wrote with a text
		// timestamp compare above every number, so a bound would drop them.
		to = time.Time{}
	}
	d, err := h.buildDigest(from, to, days)
	if err != nil {
		return out, err
	}
	out.Translations = d.Totals.Translations
	out.Sentences = d.Totals.Sentences
	out.Lookups = d.Totals.WordLookups
	fromText := ""
	if !from.IsZero() {
		fromText = from.Format("2006-01-02T15:04:05")
	}
	for _, at := range savedAt {
		if at >= fromText {
			out.Saved++
		}
	}

	byKey := map[string]int{}
	for _, t := range d.Tags {
		if t.Category == "tense" || t.Exposure == 0 {
			continue
		}
		out.Tags = append(out.Tags, statsTag{
			Key: t.Tag, Label: t.Label, Count: t.Exposure,
			Asked: t.AskedAbout, Writing: t.WritingErrors,
		})
	}
	sort.SliceStable(out.Tags, func(i, j int) bool { return out.Tags[i].Count > out.Tags[j].Count })
	if len(out.Tags) > statsTagLimit {
		out.Tags = out.Tags[:statsTagLimit]
	}
	for i, t := range out.Tags {
		byKey[t.Key] = i
	}

	tenses := append([]digestTag(nil), d.Tenses...)
	sort.SliceStable(tenses, func(i, j int) bool { return tenses[i].Exposure > tenses[j].Exposure })
	rest := 0
	for i, t := range tenses {
		if i < 3 {
			out.Tenses = append(out.Tenses, statsShare{Label: t.Label, Count: t.Exposure})
		} else {
			rest += t.Exposure
		}
	}
	if rest > 0 {
		out.Tenses = append(out.Tenses, statsShare{Label: "其他", Count: rest})
	}

	for _, w := range d.TopWords {
		if w.Count < 2 || len(out.Words) >= statsWordLimit {
			continue
		}
		out.Words = append(out.Words, statsWord{Word: w.Word, ZH: plainText(w.Meaning), Count: w.Count})
	}

	// Examples come from the newest translations, so they are ones the reader
	// still remembers.
	rows, err := h.translationsFiltered(from, to, statsExampleRows, "")
	if err == nil {
		for _, row := range rows {
			for _, s := range row.Sentences {
				for _, key := range sentenceTagKeys(s) {
					i, ok := byKey[key]
					if !ok || len(out.Tags[i].Examples) >= statsExampleLimit {
						continue
					}
					out.Tags[i].Examples = append(out.Tags[i].Examples, exampleFor(s, key))
				}
			}
		}
	}

	daily, err := h.dailySentences(now, days)
	if err != nil {
		return out, err
	}
	out.Daily = daily
	return out, nil
}

// dailySentences counts the sentences translated each of the last days days,
// oldest first, with the days nothing was read as zero.
func (h *history) dailySentences(now time.Time, days int) ([]int, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	first := today.AddDate(0, 0, -(days - 1))
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`
		SELECT date(created_at) AS day,
			SUM(CASE WHEN json_valid(sentences) THEN json_array_length(sentences) ELSE 0 END)
		FROM translations WHERE date(created_at) >= ? GROUP BY day`, first.Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]int, days)
	for rows.Next() {
		var (
			day string
			n   int
		)
		if rows.Scan(&day, &n) != nil {
			continue
		}
		at, err := time.ParseInLocation("2006-01-02", day, now.Location())
		if err != nil {
			continue
		}
		if i := int(at.Sub(first).Hours()/24 + 0.5); i >= 0 && i < days {
			out[i] = n
		}
	}
	return out, rows.Err()
}

// exampleFor splits a sentence around the part that shows the grammar point:
// the chunk whose role names it, or the predicate for a tense or the voice.
// The chunk's leaves keep no punctuation, so the part runs from where its
// first leaf starts in the sentence to where its last one ends.
func exampleFor(s Sentence, key string) statsExample {
	ex := statsExample{Before: s.EN, ZH: s.ZH}
	ch, ok := markedChunk(s.Analysis.Chunks, key)
	if !ok {
		return ex
	}
	var leaves []string
	collectLeaves(ch, &leaves)
	if len(leaves) == 0 {
		return ex
	}
	first := strings.TrimRight(leaves[0], ".,;:!?")
	last := strings.TrimRight(leaves[len(leaves)-1], ".,;:!?")
	if first == "" || last == "" {
		return ex
	}
	i := strings.Index(s.EN, first)
	if i < 0 {
		return ex
	}
	j := strings.Index(s.EN[i:], last)
	if j < 0 {
		return ex
	}
	end := i + j + len(last)
	ex.Before, ex.Mark, ex.After = s.EN[:i], s.EN[i:end], s.EN[end:]
	return ex
}

// markedChunk finds the chunk that shows the grammar point, the outermost
// one when several do.
func markedChunk(chunks []Chunk, key string) (Chunk, bool) {
	tag, ok := tagByKey[key]
	if !ok {
		return Chunk{}, false
	}
	match := func(role string) bool {
		for _, kw := range tag.Keywords {
			if strings.Contains(role, kw) {
				return true
			}
		}
		return false
	}
	if tag.Category == "tense" || tag.Category == "voice" {
		match = func(role string) bool { return strings.Contains(role, "谓语") }
	}
	// Level by level, so the main clause's predicate wins over a clause's.
	for level := chunks; len(level) > 0; {
		var next []Chunk
		for _, ch := range level {
			if match(ch.Role) {
				return ch, true
			}
			next = append(next, ch.Children...)
		}
		level = next
	}
	return Chunk{}, false
}

// collectLeaves appends the English of the chunk's leaves, in order.
func collectLeaves(ch Chunk, out *[]string) {
	if len(ch.Children) == 0 {
		if t := strings.TrimSpace(ch.EN); t != "" {
			*out = append(*out, t)
		}
		return
	}
	for _, k := range ch.Children {
		collectLeaves(k, out)
	}
}
