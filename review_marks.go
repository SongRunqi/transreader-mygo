package main

import "time"

// reviewKey names one sentence of the history: the translation it belongs to
// and its place in it, from 0.
type reviewKey struct {
	ID  int64
	Idx int
}

// review_marks is a new table, like the learning records: the Python version
// shares this file, so the tables it writes are never altered. It is created
// the first time the Reading tab needs it rather than in init, so the history
// opens as it did for those who never mark a sentence.
const reviewMarksTable = `CREATE TABLE IF NOT EXISTS review_marks (
	translation_id INTEGER NOT NULL,
	sentence_idx INTEGER NOT NULL,
	created_at REAL NOT NULL,
	PRIMARY KEY (translation_id, sentence_idx)
)`

// reviewMarks returns the sentences the reader marked to review.
func (h *history) reviewMarks() (map[reviewKey]bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.db.Exec(reviewMarksTable); err != nil {
		return nil, err
	}
	rows, err := h.db.Query(`SELECT translation_id, sentence_idx FROM review_marks`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	marks := map[reviewKey]bool{}
	for rows.Next() {
		var k reviewKey
		if err := rows.Scan(&k.ID, &k.Idx); err != nil {
			return nil, err
		}
		marks[k] = true
	}
	return marks, rows.Err()
}

// setReviewMark marks a sentence to review, or lets the mark go.
func (h *history) setReviewMark(k reviewKey, on bool, now time.Time) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, err := h.db.Exec(reviewMarksTable); err != nil {
		return err
	}
	if !on {
		_, err := h.db.Exec(`DELETE FROM review_marks WHERE translation_id = ? AND sentence_idx = ?`, k.ID, k.Idx)
		return err
	}
	_, err := h.db.Exec(`INSERT OR IGNORE INTO review_marks (translation_id, sentence_idx, created_at) VALUES (?, ?, ?)`,
		k.ID, k.Idx, float64(now.UnixNano())/1e9)
	return err
}

// countWordLookups counts the words looked up since from, or all of them
// when from is zero.
func (h *history) countWordLookups(from time.Time) (int, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var n int
	var err error
	if from.IsZero() {
		err = h.db.QueryRow(`SELECT COUNT(*) FROM word_lookups`).Scan(&n)
	} else {
		err = h.db.QueryRow(`SELECT COUNT(*) FROM word_lookups WHERE timestamp >= ?`,
			float64(from.UnixNano())/1e9).Scan(&n)
	}
	return n, err
}
