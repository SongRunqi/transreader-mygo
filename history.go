package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"transreader-go/internal/config"
)

// history is the history the Reading and Stats tabs show, in the same SQLite
// file the Python version wrote, so the translations made before are still
// there.
type history struct {
	db *sql.DB
	mu sync.Mutex
}

// historyEntry is one saved translation.
type historyEntry struct {
	ID        int64
	Timestamp time.Time
	Source    string
	App       string
	URL       string
	ElapsedMS int64
	Sentences []Sentence
}

// wordEntry is one saved word lookup.
type wordEntry struct {
	Word    string
	ZH      string
	Pos     string
	Meaning string
	At      time.Time
	App     string
	URL     string
}

// statsData is what the Stats tab shows.
type statsData struct {
	Translations int
	Sentences    int
	Words        int
	AvgMS        int64
	ByDay        []dayCount
	TopApps      []nameCount
}

type dayCount struct {
	Day   string
	Count int
}

type nameCount struct {
	Name  string
	Count int
}

// openHistory opens the database, creating its tables when it is new.
func openHistory() (*history, error) {
	path := filepath.Join(config.Dir(), "translations.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	h := &history{db: db}
	if err := h.init(); err != nil {
		db.Close()
		return nil, err
	}
	return h, nil
}

func (h *history) init() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := h.db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA busy_timeout=5000;
		CREATE TABLE IF NOT EXISTS translations (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp REAL NOT NULL,
			source_text TEXT NOT NULL,
			sentences TEXT NOT NULL,
			source_app TEXT DEFAULT '',
			source_url TEXT DEFAULT '',
			elapsed_ms INTEGER DEFAULT 0,
			created_at TEXT DEFAULT (datetime('now', 'localtime'))
		);
		CREATE TABLE IF NOT EXISTS word_lookups (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp REAL NOT NULL,
			word TEXT NOT NULL,
			result TEXT NOT NULL,
			source_app TEXT DEFAULT '',
			source_url TEXT DEFAULT '',
			created_at TEXT DEFAULT (datetime('now', 'localtime'))
		);
		CREATE INDEX IF NOT EXISTS idx_translations_timestamp ON translations(timestamp);
		CREATE INDEX IF NOT EXISTS idx_word_lookups_timestamp ON word_lookups(timestamp);
		CREATE INDEX IF NOT EXISTS idx_word_lookups_word ON word_lookups(word);

		-- The learning records are new tables: the Python version shares this
		-- file, so the tables it writes are never altered.
		CREATE TABLE IF NOT EXISTS study_sessions (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			created_at REAL NOT NULL,
			kind TEXT NOT NULL,
			range_from TEXT DEFAULT '',
			range_to TEXT DEFAULT '',
			summary TEXT DEFAULT '',
			model TEXT DEFAULT '',
			payload TEXT NOT NULL,
			schema_version INTEGER NOT NULL DEFAULT 1
		);
		CREATE TABLE IF NOT EXISTS weak_points (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id INTEGER REFERENCES study_sessions(id) ON DELETE SET NULL,
			tag TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT '',
			severity INTEGER NOT NULL DEFAULT 3,
			confidence REAL NOT NULL DEFAULT 0.5,
			status TEXT NOT NULL DEFAULT 'active',
			note TEXT DEFAULT '',
			evidence TEXT NOT NULL DEFAULT '{}',
			created_at REAL NOT NULL,
			updated_at REAL NOT NULL
		);
		CREATE TABLE IF NOT EXISTS lessons (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id INTEGER REFERENCES study_sessions(id) ON DELETE SET NULL,
			weak_point_id INTEGER REFERENCES weak_points(id) ON DELETE SET NULL,
			tag TEXT NOT NULL,
			title TEXT NOT NULL,
			body TEXT NOT NULL,
			example_ids TEXT NOT NULL DEFAULT '[]',
			created_at REAL NOT NULL
		);
		CREATE TABLE IF NOT EXISTS quizzes (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id INTEGER REFERENCES study_sessions(id) ON DELETE SET NULL,
			lesson_id INTEGER REFERENCES lessons(id) ON DELETE SET NULL,
			weak_point_id INTEGER REFERENCES weak_points(id) ON DELETE SET NULL,
			tag TEXT NOT NULL,
			type TEXT NOT NULL,
			prompt TEXT NOT NULL,
			options TEXT NOT NULL DEFAULT '[]',
			answer TEXT NOT NULL,
			explanation TEXT NOT NULL DEFAULT '',
			source_sentence_id INTEGER,
			difficulty INTEGER NOT NULL DEFAULT 2,
			due_at REAL NOT NULL,
			interval_days INTEGER NOT NULL DEFAULT 0,
			ease REAL NOT NULL DEFAULT 2.5,
			streak INTEGER NOT NULL DEFAULT 0,
			lapses INTEGER NOT NULL DEFAULT 0,
			created_at REAL NOT NULL
		);
		CREATE TABLE IF NOT EXISTS quiz_attempts (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			quiz_id INTEGER NOT NULL REFERENCES quizzes(id) ON DELETE CASCADE,
			answer TEXT NOT NULL,
			correct INTEGER NOT NULL,
			feedback TEXT NOT NULL DEFAULT '',
			created_at REAL NOT NULL
		);
		CREATE TABLE IF NOT EXISTS writing_reviews (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp REAL NOT NULL,
			original TEXT NOT NULL,
			corrected TEXT NOT NULL,
			notes TEXT NOT NULL,
			source_app TEXT DEFAULT '',
			created_at TEXT DEFAULT (datetime('now', 'localtime'))
		);
		CREATE TABLE IF NOT EXISTS meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_weak_points_tag ON weak_points(tag);
		CREATE INDEX IF NOT EXISTS idx_quizzes_due ON quizzes(due_at);
		CREATE INDEX IF NOT EXISTS idx_quiz_attempts_quiz ON quiz_attempts(quiz_id);
		CREATE INDEX IF NOT EXISTS idx_study_sessions_created ON study_sessions(created_at);
		CREATE INDEX IF NOT EXISTS idx_writing_reviews_timestamp ON writing_reviews(timestamp);
	`)
	return err
}

// saveTranslation records a finished translation.
func (h *history) saveTranslation(ts time.Time, sentences []Sentence, app, url string, elapsed time.Duration) (int64, error) {
	encoded, err := json.Marshal(sentences)
	if err != nil {
		return 0, err
	}
	text := ""
	if len(sentences) > 0 {
		parts := make([]string, 0, len(sentences))
		for _, s := range sentences {
			parts = append(parts, s.EN)
		}
		text = joinNonEmpty(parts...)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	res, err := h.db.Exec(
		`INSERT INTO translations (timestamp, source_text, sentences, source_app, source_url, elapsed_ms)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		float64(ts.UnixNano())/1e9, text, string(encoded), app, url, elapsed.Milliseconds(),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// updateSentences writes a translation's sentences back, after the reader asked
// something about one of them.
func (h *history) updateSentences(id int64, sentences []Sentence) error {
	encoded, err := json.Marshal(sentences)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err = h.db.Exec(`UPDATE translations SET sentences = ? WHERE id = ?`, string(encoded), id)
	return err
}

// saveWordLookup records a word the user looked up.
func (h *history) saveWordLookup(ts time.Time, result wordResult, app, url string) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err = h.db.Exec(
		`INSERT INTO word_lookups (timestamp, word, result, source_app, source_url)
		 VALUES (?, ?, ?, ?, ?)`,
		float64(ts.UnixNano())/1e9, result.Word, string(encoded), app, url,
	)
	return err
}

// recentTranslations returns the newest translations, for the Reading tab.
func (h *history) recentTranslations(limit int) ([]historyEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(
		`SELECT id, timestamp, source_app, source_url, elapsed_ms, sentences
		 FROM translations ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []historyEntry
	for rows.Next() {
		var (
			e        historyEntry
			ts       any
			sentence string
		)
		if err := rows.Scan(&e.ID, &ts, &e.App, &e.URL, &e.ElapsedMS, &sentence); err != nil {
			return nil, err
		}
		e.Timestamp = parseStoredTime(ts)
		_ = json.Unmarshal([]byte(sentence), &e.Sentences)
		out = append(out, e)
	}
	return out, rows.Err()
}

// recentWords returns the newest word lookups.
func (h *history) recentWords(limit int) ([]wordEntry, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(
		`SELECT timestamp, word, result, source_app, source_url
		 FROM word_lookups ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []wordEntry
	for rows.Next() {
		var (
			e   wordEntry
			ts  float64
			raw string
		)
		if err := rows.Scan(&ts, &e.Word, &raw, &e.App, &e.URL); err != nil {
			return nil, err
		}
		e.At = time.Unix(0, int64(ts*1e9))
		var parsed struct {
			Meanings []struct {
				Pos        string `json:"pos"`
				Definition string `json:"definition"`
				ZH         string `json:"zh"`
			} `json:"meanings"`
			Pos     string `json:"pos"`
			Meaning string `json:"meaning"`
			ZH      string `json:"zh"`
		}
		_ = json.Unmarshal([]byte(raw), &parsed)
		if len(parsed.Meanings) > 0 {
			e.Pos = parsed.Meanings[0].Pos
			e.ZH = parsed.Meanings[0].ZH
			e.Meaning = parsed.Meanings[0].Definition
		} else {
			e.Pos, e.ZH, e.Meaning = parsed.Pos, parsed.ZH, parsed.Meaning
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// parseStoredTime reads the timestamp column, which the Python version wrote
// as a Unix time, and as an ISO string in some rows. An ISO string without a
// zone is local time, as Python's datetime.now().isoformat() writes it and as
// the table's created_at column is. A Unix time past 1e11 is in milliseconds.
func parseStoredTime(v any) time.Time {
	switch t := v.(type) {
	case float64:
		if t > 1e11 {
			return time.UnixMilli(int64(t))
		}
		return time.Unix(0, int64(t*1e9))
	case int64:
		if t > 1e11 {
			return time.UnixMilli(t)
		}
		return time.Unix(t, 0)
	case []byte:
		return parseStoredTime(string(t))
	case string:
		t = strings.TrimSpace(t)
		if parsed, err := time.Parse(time.RFC3339Nano, t); err == nil {
			return parsed
		}
		for _, layout := range []string{"2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05.999999999", "2006-01-02T15:04", "2006-01-02 15:04"} {
			if parsed, err := time.ParseInLocation(layout, t, time.Local); err == nil {
				return parsed
			}
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return parseStoredTime(f)
		}
	}
	return time.Time{}
}

// stats counts what the Stats tab shows.
func (h *history) stats() (statsData, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var s statsData
	var avg float64
	if err := h.db.QueryRow(`SELECT COUNT(*), COALESCE(AVG(elapsed_ms),0) FROM translations`).
		Scan(&s.Translations, &avg); err != nil {
		return s, err
	}
	s.AvgMS = int64(avg)
	if err := h.db.QueryRow(`SELECT COUNT(*) FROM word_lookups`).Scan(&s.Words); err != nil {
		return s, err
	}
	rows, err := h.db.Query(`
		SELECT date(created_at) AS day, COUNT(*) FROM translations
		GROUP BY day ORDER BY day DESC LIMIT 14`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var d dayCount
		if err := rows.Scan(&d.Day, &d.Count); err == nil {
			s.ByDay = append(s.ByDay, d)
		}
	}
	rows.Close()
	rows, err = h.db.Query(`
		SELECT source_app, COUNT(*) AS n FROM translations
		WHERE source_app <> '' GROUP BY source_app ORDER BY n DESC LIMIT 6`)
	if err != nil {
		return s, err
	}
	defer rows.Close()
	for rows.Next() {
		var a nameCount
		if err := rows.Scan(&a.Name, &a.Count); err == nil {
			s.TopApps = append(s.TopApps, a)
		}
	}
	// Sentence count comes from the stored JSON, which is small enough to scan.
	rows2, err := h.db.Query(`SELECT sentences FROM translations`)
	if err == nil {
		defer rows2.Close()
		for rows2.Next() {
			var raw string
			if rows2.Scan(&raw) == nil {
				var sentences []Sentence
				if json.Unmarshal([]byte(raw), &sentences) == nil {
					s.Sentences += len(sentences)
				}
			}
		}
	}
	return s, nil
}

func (h *history) close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.db == nil {
		return nil
	}
	return h.db.Close()
}

var _ = fmt.Sprintf
