package main

import (
	"strings"
	"time"
)

// lookupSummary is what the history knows of one word: how often it was
// looked up, and the newest lookup's app, time and full result.
type lookupSummary struct {
	Count int
	App   string
	At    time.Time
	Raw   string // the newest lookup's wordResult, as JSON
}

// lookupSummaries groups the word lookups by word, for the 词库 tab, which
// shows each saved word's whole entry and how often it was looked up.
// Words are keyed in lower case.
func (h *history) lookupSummaries() (map[string]lookupSummary, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`
		SELECT g.w, g.n, l.timestamp, COALESCE(l.source_app, ''), l.result
		FROM (SELECT lower(trim(word)) AS w, COUNT(*) AS n, MAX(id) AS id
		      FROM word_lookups GROUP BY lower(trim(word))) g
		JOIN word_lookups l ON l.id = g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]lookupSummary{}
	for rows.Next() {
		var (
			word, app, raw string
			n              int
			ts             float64
		)
		if err := rows.Scan(&word, &n, &ts, &app, &raw); err != nil {
			return nil, err
		}
		out[strings.ToLower(strings.TrimSpace(word))] = lookupSummary{
			Count: n, App: app, At: time.Unix(0, int64(ts*1e9)), Raw: raw,
		}
	}
	return out, rows.Err()
}
