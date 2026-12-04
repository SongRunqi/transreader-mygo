package main

import (
	"encoding/json"
	"sort"
	"time"
)

// digestTag is one grammar point the history talks about. Exposure is how
// often it appeared; the other counts are the evidence that the reader has a
// gap, which exposure alone cannot show.
type digestTag struct {
	Tag           string  `json:"tag"`
	Label         string  `json:"label"`
	Category      string  `json:"category"`
	Exposure      int     `json:"exposure"`
	AskedAbout    int     `json:"askedAbout"`
	WritingErrors int     `json:"writingErrors"`
	QuizAttempts  int     `json:"quizAttempts"`
	QuizAccuracy  float64 `json:"quizAccuracy"`
	Score         float64 `json:"score"`
	SentenceIDs   []int64 `json:"sentenceIds"`
	Example       string  `json:"example,omitempty"`
}

type digestTotals struct {
	Translations   int `json:"translations"`
	Sentences      int `json:"sentences"`
	WordLookups    int `json:"wordLookups"`
	UniqueWords    int `json:"uniqueWords"`
	Explanations   int `json:"explanations"`
	WritingReviews int `json:"writingReviews"`
	StudySessions  int `json:"studySessions"`
}

type digestWord struct {
	Word     string `json:"word"`
	Count    int    `json:"count"`
	Meaning  string `json:"meaning,omitempty"`
	LastSeen string `json:"lastSeen"`
}

type digestQuestion struct {
	SentenceID int64  `json:"sentenceId"`
	Selected   string `json:"selected"`
	Question   string `json:"question"`
	At         string `json:"at"`
}

type digestWritingError struct {
	Type     string   `json:"type"`
	Label    string   `json:"label"`
	Count    int      `json:"count"`
	Examples []string `json:"examples"`
}

type digestSession struct {
	ID      int64    `json:"id"`
	At      string   `json:"at"`
	Summary string   `json:"summary"`
	Tags    []string `json:"tags"`
}

type digestData struct {
	Range struct {
		From string `json:"from"`
		To   string `json:"to"`
		Days int    `json:"days"`
	} `json:"range"`
	TaxonomyVersion  int                  `json:"taxonomyVersion"`
	Totals           digestTotals         `json:"totals"`
	Tags             []digestTag          `json:"tags"`
	Tenses           []digestTag          `json:"tenses"`
	TopWords         []digestWord         `json:"topWords"`
	RecentQuestions  []digestQuestion     `json:"recentQuestions"`
	WritingErrors    []digestWritingError `json:"writingErrors"`
	PreviousSessions []digestSession      `json:"previousSessions"`
}

// buildDigest aggregates one period of the history into what a coaching
// session starts from. It keeps exposing the raw ids so the skill can quote
// the reader's own sentences.
func (h *history) buildDigest(from, to time.Time, days int) (digestData, error) {
	var d digestData
	d.Range.From = from.Format("2006-01-02")
	d.Range.To = to.Format("2006-01-02")
	d.Range.Days = days
	d.TaxonomyVersion = taxonomyVersion
	d.Tags = []digestTag{}
	d.Tenses = []digestTag{}
	d.TopWords = []digestWord{}
	d.RecentQuestions = []digestQuestion{}
	d.WritingErrors = []digestWritingError{}
	d.PreviousSessions = []digestSession{}

	translations, err := h.translationsFiltered(from, to, 0, "")
	if err != nil {
		return d, err
	}
	type agg struct {
		exposure     int
		asked        int
		writing      int
		quizAttempts int
		quizCorrect  int
		sentenceIDs  []int64
		seenIDs      map[int64]bool
		example      string
	}
	byTag := map[string]*agg{}
	get := func(key string) *agg {
		a := byTag[key]
		if a == nil {
			a = &agg{}
			byTag[key] = a
		}
		return a
	}
	d.Totals.Translations = len(translations)
	for _, row := range translations {
		d.Totals.Sentences += len(row.Sentences)
		for _, s := range row.Sentences {
			for _, key := range sentenceTagKeys(s) {
				a := get(key)
				a.exposure++
				if a.seenIDs == nil {
					a.seenIDs = map[int64]bool{}
				}
				if !a.seenIDs[row.ID] && len(a.sentenceIDs) < 20 {
					a.seenIDs[row.ID] = true
					a.sentenceIDs = append(a.sentenceIDs, row.ID)
				}
				if a.example == "" {
					a.example = truncate(s.EN, 160)
				}
			}
			for _, ex := range s.Explanations {
				d.Totals.Explanations++
				keys := tagKeysInFreeText(ex.Selected + " " + ex.Question)
				for _, key := range keys {
					get(key).asked++
				}
				if len(d.RecentQuestions) < 10 {
					d.RecentQuestions = append(d.RecentQuestions, digestQuestion{
						SentenceID: row.ID, Selected: truncate(ex.Selected, 80),
						Question: truncate(ex.Question, 120), At: ex.At,
					})
				}
			}
		}
	}

	words, err := h.wordLookupsFiltered(from, to, 0, "")
	if err != nil {
		return d, err
	}
	d.Totals.WordLookups = len(words)
	wordAgg := map[string]*digestWord{}
	for _, w := range words {
		key := lowerWord(w.Word)
		dw := wordAgg[key]
		if dw == nil {
			dw = &digestWord{Word: w.Word}
			wordAgg[key] = dw
		}
		dw.Count++
		seen := w.At.Format("2006-01-02")
		if dw.LastSeen == "" || seen > dw.LastSeen {
			dw.LastSeen = seen
			var parsed wordResult
			if json.Unmarshal([]byte(w.Raw), &parsed) == nil && len(parsed.Meanings) > 0 {
				dw.Meaning = parsed.Meanings[0].ZH
			}
		}
	}
	d.Totals.UniqueWords = len(wordAgg)
	for _, w := range wordAgg {
		d.TopWords = append(d.TopWords, *w)
	}
	sort.Slice(d.TopWords, func(i, j int) bool {
		if d.TopWords[i].Count != d.TopWords[j].Count {
			return d.TopWords[i].Count > d.TopWords[j].Count
		}
		return d.TopWords[i].LastSeen > d.TopWords[j].LastSeen
	})
	if len(d.TopWords) > 30 {
		d.TopWords = d.TopWords[:30]
	}

	writings, err := h.writingReviewsFiltered(from, to, 0)
	if err != nil {
		return d, err
	}
	d.Totals.WritingReviews = len(writings)
	writingAgg := map[string]*digestWritingError{}
	for _, wr := range writings {
		for _, note := range wr.Notes {
			key := writingNoteTagKey(note)
			if key == "" {
				key = note.Type
			}
			if key == "" {
				continue
			}
			we := writingAgg[key]
			if we == nil {
				we = &digestWritingError{Type: key, Label: tagLabel(key)}
				writingAgg[key] = we
			}
			we.Count++
			if len(we.Examples) < 3 {
				we.Examples = append(we.Examples, truncate(wr.Corrected, 160))
			}
			if tag, ok := tagByKey[key]; ok {
				get(key).writing++
				_ = tag
			}
		}
	}
	for _, we := range writingAgg {
		d.WritingErrors = append(d.WritingErrors, *we)
	}
	sort.Slice(d.WritingErrors, func(i, j int) bool { return d.WritingErrors[i].Count > d.WritingErrors[j].Count })

	// Quiz evidence: attempts in this period, grouped by the quiz's tag.
	quizRows, err := h.quizStatsByTag(from, to)
	if err == nil {
		for tag, stats := range quizRows {
			a := get(tag)
			a.quizAttempts += stats.attempts
			a.quizCorrect += stats.correct
		}
	}

	for key, a := range byTag {
		t, ok := tagByKey[key]
		if !ok {
			continue
		}
		dt := digestTag{
			Tag: key, Label: t.Label, Category: t.Category,
			Exposure: a.exposure, AskedAbout: a.asked, WritingErrors: a.writing,
			QuizAttempts: a.quizAttempts, SentenceIDs: a.sentenceIDs,
			Example: a.example,
		}
		if a.quizAttempts > 0 {
			dt.QuizAccuracy = float64(a.quizCorrect) / float64(a.quizAttempts)
		}
		dt.Score = float64(a.writing)*3 + float64(a.asked)*2 +
			float64(a.quizAttempts-a.quizCorrect)*2 + minFloat(float64(a.exposure)*0.05, 2)
		d.Tags = append(d.Tags, dt)
	}
	sort.Slice(d.Tags, func(i, j int) bool {
		if d.Tags[i].Score != d.Tags[j].Score {
			return d.Tags[i].Score > d.Tags[j].Score
		}
		return d.Tags[i].Exposure > d.Tags[j].Exposure
	})
	for _, t := range d.Tags {
		if t.Category == "tense" {
			d.Tenses = append(d.Tenses, t)
		}
	}

	sessions, err := h.recentStudySessions(5)
	if err == nil {
		for _, s := range sessions {
			tags := s.Tags
			if tags == nil {
				tags = []string{}
			}
			d.PreviousSessions = append(d.PreviousSessions, digestSession{
				ID: s.ID, At: s.At.Format("2006-01-02"), Summary: s.Summary, Tags: tags,
			})
		}
	}
	if n, err := h.countStudySessions(from, to); err == nil {
		d.Totals.StudySessions = n
	}
	sort.Slice(d.RecentQuestions, func(i, j int) bool { return d.RecentQuestions[i].At > d.RecentQuestions[j].At })
	return d, nil
}

type quizTagStats struct {
	attempts int
	correct  int
}

func (h *history) quizStatsByTag(from, to time.Time) (map[string]quizTagStats, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`
		SELECT q.tag, COUNT(a.id), COALESCE(SUM(a.correct), 0)
		FROM quiz_attempts a JOIN quizzes q ON q.id = a.quiz_id
		WHERE a.created_at >= ? AND a.created_at < ?
		GROUP BY q.tag`,
		float64(from.UnixNano())/1e9, float64(to.UnixNano())/1e9)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]quizTagStats{}
	for rows.Next() {
		var tag string
		var s quizTagStats
		if err := rows.Scan(&tag, &s.attempts, &s.correct); err == nil {
			out[tag] = s
		}
	}
	return out, rows.Err()
}

func (h *history) countStudySessions(from, to time.Time) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var n int
	err := h.db.QueryRow(`SELECT COUNT(*) FROM study_sessions WHERE created_at >= ? AND created_at < ?`,
		float64(from.UnixNano())/1e9, float64(to.UnixNano())/1e9).Scan(&n)
	return n, err
}

func lowerWord(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
