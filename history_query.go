package main

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// translationRow is one row of the translations table with its sentences
// decoded, as the CLI and the digest read it.
type translationRow struct {
	ID         int64
	At         time.Time
	SourceText string
	App        string
	URL        string
	ElapsedMS  int64
	Sentences  []Sentence
}

// wordLookupRow is one saved lookup, with the provider's JSON kept raw so a
// caller can decide what to decode.
type wordLookupRow struct {
	ID   int64
	At   time.Time
	Word string
	Raw  string
	App  string
	URL  string
}

// writingNote is one change the writing assist made, as promptGrammarFix
// reports it in a chunk.
type writingNote struct {
	Type   string `json:"type"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// writingReview is one grammar fix the writing assist made.
type writingReview struct {
	ID        int64
	At        time.Time
	Original  string
	Corrected string
	Notes     []writingNote
	App       string
}

// translationsFiltered returns translations newest first, within the range and
// matching q when they are set. A limit of 0 means no limit.
func (h *history) translationsFiltered(from, to time.Time, limit int, q string) ([]translationRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	where := []string{"1=1"}
	var params []any
	if !from.IsZero() {
		where = append(where, "timestamp >= ?")
		params = append(params, float64(from.UnixNano())/1e9)
	}
	if !to.IsZero() {
		where = append(where, "timestamp < ?")
		params = append(params, float64(to.UnixNano())/1e9)
	}
	if q = strings.TrimSpace(q); q != "" {
		like := "%" + q + "%"
		where = append(where, "(source_text LIKE ? OR sentences LIKE ?)")
		params = append(params, like, like)
	}
	query := `SELECT id, timestamp, source_text, source_app, source_url, elapsed_ms, sentences
		FROM translations WHERE ` + strings.Join(where, " AND ") + ` ORDER BY id DESC`
	if limit > 0 {
		query += " LIMIT ?"
		params = append(params, limit)
	}
	rows, err := h.db.Query(query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []translationRow
	for rows.Next() {
		var (
			r    translationRow
			ts   any
			text string
		)
		if err := rows.Scan(&r.ID, &ts, &r.SourceText, &r.App, &r.URL, &r.ElapsedMS, &text); err != nil {
			return nil, err
		}
		r.At = parseStoredTime(ts)
		_ = json.Unmarshal([]byte(text), &r.Sentences)
		out = append(out, r)
	}
	return out, rows.Err()
}

// translationByID returns one translation with all its sentences.
func (h *history) translationByID(id int64) (translationRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var (
		r    translationRow
		ts   any
		text string
	)
	err := h.db.QueryRow(`SELECT id, timestamp, source_text, source_app, source_url, elapsed_ms, sentences
		FROM translations WHERE id = ?`, id).
		Scan(&r.ID, &ts, &r.SourceText, &r.App, &r.URL, &r.ElapsedMS, &text)
	if err != nil {
		return r, err
	}
	r.At = parseStoredTime(ts)
	_ = json.Unmarshal([]byte(text), &r.Sentences)
	return r, nil
}

// wordLookupsFiltered returns saved lookups newest first.
func (h *history) wordLookupsFiltered(from, to time.Time, limit int, q string) ([]wordLookupRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	where := []string{"1=1"}
	var params []any
	if !from.IsZero() {
		where = append(where, "timestamp >= ?")
		params = append(params, float64(from.UnixNano())/1e9)
	}
	if !to.IsZero() {
		where = append(where, "timestamp < ?")
		params = append(params, float64(to.UnixNano())/1e9)
	}
	if q = strings.TrimSpace(q); q != "" {
		where = append(where, "word LIKE ?")
		params = append(params, "%"+q+"%")
	}
	query := `SELECT id, timestamp, word, result, source_app, source_url FROM word_lookups WHERE ` +
		strings.Join(where, " AND ") + ` ORDER BY id DESC`
	if limit > 0 {
		query += " LIMIT ?"
		params = append(params, limit)
	}
	rows, err := h.db.Query(query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []wordLookupRow
	for rows.Next() {
		var (
			r  wordLookupRow
			ts float64
		)
		if err := rows.Scan(&r.ID, &ts, &r.Word, &r.Raw, &r.App, &r.URL); err != nil {
			return nil, err
		}
		r.At = time.Unix(0, int64(ts*1e9))
		out = append(out, r)
	}
	return out, rows.Err()
}

// saveWritingReview records the grammar fixes of one writing assist run.
func (h *history) saveWritingReview(at time.Time, original, corrected string, notes []writingNote, app string) error {
	encoded, err := json.Marshal(notes)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err = h.db.Exec(`INSERT INTO writing_reviews (timestamp, original, corrected, notes, source_app)
		VALUES (?, ?, ?, ?, ?)`,
		float64(at.UnixNano())/1e9, original, corrected, string(encoded), app)
	return err
}

// writingReviewsFiltered returns grammar fixes newest first.
func (h *history) writingReviewsFiltered(from, to time.Time, limit int) ([]writingReview, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	where := []string{"1=1"}
	var params []any
	if !from.IsZero() {
		where = append(where, "timestamp >= ?")
		params = append(params, float64(from.UnixNano())/1e9)
	}
	if !to.IsZero() {
		where = append(where, "timestamp < ?")
		params = append(params, float64(to.UnixNano())/1e9)
	}
	query := `SELECT id, timestamp, original, corrected, notes, source_app
		FROM writing_reviews WHERE ` + strings.Join(where, " AND ") + ` ORDER BY id DESC`
	if limit > 0 {
		query += " LIMIT ?"
		params = append(params, limit)
	}
	rows, err := h.db.Query(query, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []writingReview
	for rows.Next() {
		var (
			r    writingReview
			ts   float64
			note string
		)
		if err := rows.Scan(&r.ID, &ts, &r.Original, &r.Corrected, &note, &r.App); err != nil {
			return nil, err
		}
		r.At = time.Unix(0, int64(ts*1e9))
		_ = json.Unmarshal([]byte(note), &r.Notes)
		out = append(out, r)
	}
	return out, rows.Err()
}

// metaValue reads one meta key, returning "" when it is unset.
func (h *history) metaValue(key string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var value string
	if err := h.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&value); err != nil {
		if err == sql.ErrNoRows {
			return ""
		}
		return ""
	}
	return value
}

// setMetaValue writes one meta key.
func (h *history) setMetaValue(key, value string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.db.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}
