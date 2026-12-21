package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"transreader-go/internal/apperr"
)

// studyBundle is what a coaching turn writes back: the diagnosis, the lesson
// it taught, and the quizzes it made. The raw JSON is kept with the session so
// a later tool can replay it.
type studyBundle struct {
	Kind       string        `json:"kind"`
	Range      *bundleRange  `json:"range,omitempty"`
	Model      string        `json:"model,omitempty"`
	Summary    string        `json:"summary,omitempty"`
	WeakPoints []bundleWeak  `json:"weakPoints,omitempty"`
	Lesson     *bundleLesson `json:"lesson,omitempty"`
	Quizzes    []bundleQuiz  `json:"quizzes,omitempty"`
}

type bundleRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type bundleWeak struct {
	Tag        string          `json:"tag"`
	Severity   int             `json:"severity"`
	Confidence float64         `json:"confidence"`
	Note       string          `json:"note,omitempty"`
	Evidence   json.RawMessage `json:"evidence,omitempty"`
}

type bundleLesson struct {
	Tag        string  `json:"tag"`
	Title      string  `json:"title"`
	Body       string  `json:"body"`
	ExampleIDs []int64 `json:"exampleIds,omitempty"`
}

type bundleQuiz struct {
	Tag              string   `json:"tag"`
	Type             string   `json:"type"`
	Prompt           string   `json:"prompt"`
	Options          []string `json:"options,omitempty"`
	Answer           string   `json:"answer"`
	Explanation      string   `json:"explanation,omitempty"`
	SourceSentenceID int64    `json:"sourceSentenceId,omitempty"`
	Difficulty       int      `json:"difficulty"`
}

type studySessionRow struct {
	ID        int64
	At        time.Time
	Kind      string
	Summary   string
	Model     string
	Tags      []string
	WeakCount int
	QuizCount int
}

type storedQuiz struct {
	ID               int64
	SessionID        int64
	LessonID         int64
	WeakPointID      int64
	Tag              string
	Type             string
	Prompt           string
	Options          []string
	Answer           string
	Explanation      string
	SourceSentenceID int64
	Difficulty       int
	DueAt            time.Time
	IntervalDays     int
	Ease             float64
	Streak           int
	Lapses           int
}

// validateStudy checks a bundle before anything is written, so a malformed
// lesson from an agent fails whole rather than half-saved.
func (h *history) validateStudy(b studyBundle) error {
	switch b.Kind {
	case "", "diagnosis", "lesson", "quiz", "review":
	default:
		return apperr.WithHint("usage", "kind 只能是 diagnosis/lesson/quiz/review", "")
	}
	if len(b.WeakPoints) == 0 && b.Lesson == nil && len(b.Quizzes) == 0 {
		return apperr.WithHint("usage", "没有要保存的内容：weakPoints、lesson、quizzes 至少有一项", "")
	}
	if len(b.Quizzes) > 20 {
		return apperr.WithHint("usage", "一次最多保存 20 道题", "")
	}
	for i, w := range b.WeakPoints {
		if _, ok := tagForName(w.Tag); !ok {
			return apperr.WithHint("usage", fmt.Sprintf("weakPoints[%d].tag 不在词表里：%s", i, w.Tag),
				"可用标签见 references/grammar-taxonomy.md")
		}
		if w.Severity != 0 && (w.Severity < 1 || w.Severity > 5) {
			return apperr.WithHint("usage", fmt.Sprintf("weakPoints[%d].severity 必须是 1–5", i), "")
		}
		if w.Confidence < 0 || w.Confidence > 1 {
			return apperr.WithHint("usage", fmt.Sprintf("weakPoints[%d].confidence 必须是 0–1", i), "")
		}
		if len(w.Evidence) > 0 && !json.Valid(w.Evidence) {
			return apperr.WithHint("usage", fmt.Sprintf("weakPoints[%d].evidence 不是合法 JSON", i), "")
		}
	}
	if b.Lesson != nil {
		if _, ok := tagForName(b.Lesson.Tag); !ok {
			return apperr.WithHint("usage", "lesson.tag 不在词表里："+b.Lesson.Tag, "")
		}
		if strings.TrimSpace(b.Lesson.Title) == "" || strings.TrimSpace(b.Lesson.Body) == "" {
			return apperr.WithHint("usage", "lesson 需要 title 和 body", "")
		}
		for _, id := range b.Lesson.ExampleIDs {
			if !h.translationExists(id) {
				return apperr.WithHint("usage", fmt.Sprintf("lesson.exampleIds 里的 %d 不存在", id), "")
			}
		}
	}
	for i, q := range b.Quizzes {
		if _, ok := tagForName(q.Tag); !ok {
			return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d].tag 不在词表里：%s", i, q.Tag), "")
		}
		switch q.Type {
		case "choice", "fill", "correct", "translate":
		case "":
			return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d].type 不能为空", i), "")
		default:
			return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d].type 只能是 choice/fill/correct/translate", i), "")
		}
		if strings.TrimSpace(q.Prompt) == "" || strings.TrimSpace(q.Answer) == "" {
			return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d] 需要 prompt 和 answer", i), "")
		}
		if q.Difficulty == 0 {
			q.Difficulty = 2
		}
		if q.Difficulty < 1 || q.Difficulty > 5 {
			return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d].difficulty 必须是 1–5", i), "")
		}
		if q.Type == "choice" {
			if len(q.Options) < 2 {
				return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d] 是选择题，至少需要两个选项", i), "")
			}
			if !choiceAnswerMatchesOptions(q.Answer, q.Options) {
				return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d].answer 必须是选项之一或其字母", i), "")
			}
		}
		if q.SourceSentenceID > 0 && !h.translationExists(q.SourceSentenceID) {
			return apperr.WithHint("usage", fmt.Sprintf("quizzes[%d].sourceSentenceId 不存在：%d", i, q.SourceSentenceID), "")
		}
	}
	return nil
}

func choiceAnswerMatchesOptions(answer string, options []string) bool {
	a := strings.TrimSpace(answer)
	if len(a) == 1 {
		i := int(a[0])
		if a[0] >= 'a' && a[0] <= 'z' {
			i = int(a[0]-'a') + 'A'
		}
		if i >= 'A' && i < 'A'+len(options) {
			return true
		}
	}
	for _, opt := range options {
		if strings.EqualFold(strings.TrimSpace(opt), a) {
			return true
		}
	}
	return false
}

func (h *history) translationExists(id int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	var n int
	return h.db.QueryRow(`SELECT COUNT(*) FROM translations WHERE id = ?`, id).Scan(&n) == nil && n > 0
}

// saveStudy writes the bundle in one transaction and returns the ids a caller
// quotes afterwards.
func (h *history) saveStudy(b studyBundle, raw []byte, now time.Time) (map[string]any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	tx, err := h.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	kind := b.Kind
	if kind == "" {
		kind = "review"
	}
	rangeFrom, rangeTo := "", ""
	if b.Range != nil {
		rangeFrom, rangeTo = b.Range.From, b.Range.To
	}
	res, err := tx.Exec(`INSERT INTO study_sessions
		(created_at, kind, range_from, range_to, summary, model, payload, schema_version)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1)`,
		float64(now.UnixNano())/1e9, kind, rangeFrom, rangeTo, b.Summary, b.Model, string(raw))
	if err != nil {
		return nil, err
	}
	sessionID, _ := res.LastInsertId()

	weakIDs := []int64{}
	weakByTag := map[string]int64{}
	for _, w := range b.WeakPoints {
		w.Tag = canonicalTag(w.Tag)
		evidence := "{}"
		if len(w.Evidence) > 0 {
			evidence = string(w.Evidence)
		}
		confidence := w.Confidence
		if confidence == 0 {
			confidence = 0.5
		}
		severity := w.Severity
		if severity == 0 {
			severity = 3
		}
		res, err := tx.Exec(`INSERT INTO weak_points
			(session_id, tag, label, severity, confidence, status, note, evidence, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, 'active', ?, ?, ?, ?)`,
			sessionID, w.Tag, tagLabel(w.Tag), severity, confidence, w.Note, evidence,
			float64(now.UnixNano())/1e9, float64(now.UnixNano())/1e9)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		weakIDs = append(weakIDs, id)
		if _, ok := weakByTag[w.Tag]; !ok {
			weakByTag[w.Tag] = id
		}
	}

	var lessonID int64
	if b.Lesson != nil {
		b.Lesson.Tag = canonicalTag(b.Lesson.Tag)
		examples, _ := json.Marshal(b.Lesson.ExampleIDs)
		res, err := tx.Exec(`INSERT INTO lessons
			(session_id, weak_point_id, tag, title, body, example_ids, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			sessionID, weakByTag[b.Lesson.Tag], b.Lesson.Tag, b.Lesson.Title, b.Lesson.Body,
			string(examples), float64(now.UnixNano())/1e9)
		if err != nil {
			return nil, err
		}
		lessonID, _ = res.LastInsertId()
	}

	quizIDs := []int64{}
	for _, q := range b.Quizzes {
		q.Tag = canonicalTag(q.Tag)
		options, _ := json.Marshal(q.Options)
		if q.Difficulty == 0 {
			q.Difficulty = 2
		}
		res, err := tx.Exec(`INSERT INTO quizzes
			(session_id, lesson_id, weak_point_id, tag, type, prompt, options, answer,
			 explanation, source_sentence_id, difficulty, due_at, interval_days, ease, streak, lapses, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0, 2.5, 0, 0, ?)`,
			sessionID, lessonID, weakByTag[q.Tag], q.Tag, q.Type, q.Prompt, string(options),
			q.Answer, q.Explanation, nullableID(q.SourceSentenceID), q.Difficulty,
			float64(now.UnixNano())/1e9, float64(now.UnixNano())/1e9)
		if err != nil {
			return nil, err
		}
		id, _ := res.LastInsertId()
		quizIDs = append(quizIDs, id)
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	out := map[string]any{"sessionId": sessionID, "weakPointIds": weakIDs, "quizIds": quizIDs}
	if lessonID > 0 {
		out["lessonId"] = lessonID
	}
	return out, nil
}

func nullableID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}

// recentStudySessions returns the newest sessions with their tags and counts.
func (h *history) recentStudySessions(limit int) ([]studySessionRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`SELECT id, created_at, kind, summary, model FROM study_sessions ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	var out []studySessionRow
	for rows.Next() {
		var (
			s  studySessionRow
			ts float64
		)
		if err := rows.Scan(&s.ID, &ts, &s.Kind, &s.Summary, &s.Model); err != nil {
			rows.Close()
			return nil, err
		}
		s.At = time.Unix(0, int64(ts*1e9))
		out = append(out, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	// The connection pool holds one connection: the rows must be closed before
	// the per-session queries, or the second query waits for the first forever.
	for i := range out {
		out[i].Tags, _ = h.tagsLocked(out[i].ID)
		if out[i].Tags == nil {
			out[i].Tags = []string{}
		}
		_ = h.db.QueryRow(`SELECT COUNT(*) FROM weak_points WHERE session_id = ?`, out[i].ID).Scan(&out[i].WeakCount)
		_ = h.db.QueryRow(`SELECT COUNT(*) FROM quizzes WHERE session_id = ?`, out[i].ID).Scan(&out[i].QuizCount)
	}
	return out, nil
}

func (h *history) tagsLocked(sessionID int64) ([]string, error) {
	rows, err := h.db.Query(`SELECT DISTINCT tag FROM weak_points WHERE session_id = ? ORDER BY tag`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tags []string
	for rows.Next() {
		var tag string
		if rows.Scan(&tag) == nil {
			tags = append(tags, tag)
		}
	}
	return tags, rows.Err()
}

// dueQuizzes returns the quizzes whose next review has arrived. The answer is
// deliberately not part of storedQuiz's JSON shape here; the command shapes
// the output itself.
func (h *history) dueQuizzes(now time.Time, limit int) ([]storedQuiz, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`SELECT id, COALESCE(session_id,0), COALESCE(lesson_id,0), COALESCE(weak_point_id,0),
		tag, type, prompt, options, answer, explanation, COALESCE(source_sentence_id,0), difficulty,
		due_at, interval_days, ease, streak, lapses
		FROM quizzes WHERE due_at <= ? ORDER BY due_at, id LIMIT ?`,
		float64(now.UnixNano())/1e9, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []storedQuiz
	for rows.Next() {
		q, err := scanQuiz(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, q)
	}
	return out, rows.Err()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanQuiz(row rowScanner) (storedQuiz, error) {
	var (
		q       storedQuiz
		options string
		due     float64
	)
	err := row.Scan(&q.ID, &q.SessionID, &q.LessonID, &q.WeakPointID, &q.Tag, &q.Type,
		&q.Prompt, &options, &q.Answer, &q.Explanation, &q.SourceSentenceID, &q.Difficulty,
		&due, &q.IntervalDays, &q.Ease, &q.Streak, &q.Lapses)
	if err != nil {
		return q, err
	}
	_ = json.Unmarshal([]byte(options), &q.Options)
	q.DueAt = time.Unix(0, int64(due*1e9))
	return q, nil
}

func (h *history) quizByID(id int64) (storedQuiz, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row := h.db.QueryRow(`SELECT id, COALESCE(session_id,0), COALESCE(lesson_id,0), COALESCE(weak_point_id,0),
		tag, type, prompt, options, answer, explanation, COALESCE(source_sentence_id,0), difficulty,
		due_at, interval_days, ease, streak, lapses FROM quizzes WHERE id = ?`, id)
	return scanQuiz(row)
}

// gradeQuiz reports whether answer is right, and whether the type can be
// graded without the agent's judgement.
func gradeQuiz(q storedQuiz, answer string) (correct bool, automatic bool) {
	switch q.Type {
	case "choice":
		return normalizeChoice(answer, q.Options) == normalizeChoice(q.Answer, q.Options), true
	case "fill":
		for _, want := range strings.Split(q.Answer, "|") {
			if strings.EqualFold(collapseSpaces(answer), collapseSpaces(want)) {
				return true, true
			}
		}
		return false, true
	default:
		return false, false
	}
}

func normalizeChoice(v string, options []string) string {
	v = strings.TrimSpace(v)
	if len(v) == 1 {
		c := v[0]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		if c >= 'A' && c < 'A'+byte(len(options)) {
			return strings.ToLower(strings.TrimSpace(options[int(c-'A')]))
		}
	}
	return strings.ToLower(collapseSpaces(v))
}

func collapseSpaces(s string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
}

// scheduleQuiz advances the spaced repetition state.
func scheduleQuiz(interval int, ease float64, streak, lapses int, due time.Time, correct bool, now time.Time) (int, float64, int, int, time.Time) {
	if ease <= 0 {
		ease = 2.5
	}
	if correct {
		if interval < 1 {
			// The first correct answer schedules the next day, not immediately
			// after multiplying the empty interval.
			interval = 1
		} else {
			interval = int(math.Round(float64(interval) * ease))
			if interval < 1 {
				interval = 1
			}
			if interval > 120 {
				interval = 120
			}
		}
		ease = math.Min(3.0, ease+0.1)
		streak++
	} else {
		interval = 1
		ease = math.Max(1.3, ease-0.2)
		streak = 0
		lapses++
	}
	return interval, ease, streak, lapses, now.AddDate(0, 0, interval)
}

// recordAnswer writes one attempt and updates the quiz's schedule.
func (h *history) recordAnswer(q storedQuiz, answer, feedback string, correct bool, now time.Time) (int, time.Time, error) {
	interval, ease, streak, lapses, due := scheduleQuiz(q.IntervalDays, q.Ease, q.Streak, q.Lapses, q.DueAt, correct, now)
	h.mu.Lock()
	defer h.mu.Unlock()
	tx, err := h.db.Begin()
	if err != nil {
		return 0, time.Time{}, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO quiz_attempts (quiz_id, answer, correct, feedback, created_at)
		VALUES (?, ?, ?, ?, ?)`, q.ID, answer, boolInt(correct), feedback, float64(now.UnixNano())/1e9); err != nil {
		return 0, time.Time{}, err
	}
	if _, err := tx.Exec(`UPDATE quizzes SET interval_days = ?, ease = ?, streak = ?, lapses = ?, due_at = ?
		WHERE id = ?`, interval, ease, streak, lapses, float64(due.UnixNano())/1e9, q.ID); err != nil {
		return 0, time.Time{}, err
	}
	if q.WeakPointID > 0 {
		_, _ = tx.Exec(`UPDATE weak_points SET updated_at = ? WHERE id = ?`,
			float64(now.UnixNano())/1e9, q.WeakPointID)
	}
	if err := tx.Commit(); err != nil {
		return 0, time.Time{}, err
	}
	return interval, due, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// weakPointRow is one weakness with its measured accuracy.
type weakPointRow struct {
	ID         int64
	At         time.Time
	Tag        string
	Severity   int
	Confidence float64
	Status     string
	Note       string
	Evidence   string
	Attempts   int
	Correct    int
}

func (h *history) weakPoints(limit int) ([]weakPointRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`SELECT id, updated_at, tag, severity, confidence, status, note, evidence
		FROM weak_points ORDER BY severity DESC, updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	var out []weakPointRow
	for rows.Next() {
		var (
			w  weakPointRow
			ts float64
		)
		if err := rows.Scan(&w.ID, &ts, &w.Tag, &w.Severity, &w.Confidence, &w.Status, &w.Note, &w.Evidence); err != nil {
			rows.Close()
			return nil, err
		}
		w.At = time.Unix(0, int64(ts*1e9))
		out = append(out, w)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	for i := range out {
		_ = h.db.QueryRow(`SELECT COUNT(a.id), COALESCE(SUM(a.correct),0)
			FROM quiz_attempts a JOIN quizzes q ON q.id = a.quiz_id WHERE q.tag = ?`, out[i].Tag).
			Scan(&out[i].Attempts, &out[i].Correct)
	}
	return out, nil
}

func (h *history) deleteStudySession(id int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	tx, err := h.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, _ = tx.Exec(`DELETE FROM quiz_attempts WHERE quiz_id IN (SELECT id FROM quizzes WHERE session_id = ?)`, id)
	_, _ = tx.Exec(`DELETE FROM quizzes WHERE session_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM lessons WHERE session_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM weak_points WHERE session_id = ?`, id)
	res, err := tx.Exec(`DELETE FROM study_sessions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

// exportStudy renders the learning record as Markdown for a person to read.
func (h *history) exportStudy() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	rows, err := h.db.Query(`SELECT id, created_at, kind, summary FROM study_sessions ORDER BY id DESC`)
	if err != nil {
		return "", err
	}
	type session struct {
		id      int64
		ts      float64
		kind    string
		summary string
	}
	var sessions []session
	for rows.Next() {
		var s session
		if err := rows.Scan(&s.id, &s.ts, &s.kind, &s.summary); err != nil {
			rows.Close()
			return "", err
		}
		sessions = append(sessions, s)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# TransReader 学习记录\n\n")
	for _, s := range sessions {
		at := time.Unix(0, int64(s.ts*1e9)).Format("2006-01-02 15:04")
		fmt.Fprintf(&b, "## #%d %s · %s\n\n%s\n\n", s.id, at, s.kind, s.summary)
		weakRows, err := h.db.Query(`SELECT tag, severity, note FROM weak_points WHERE session_id = ?`, s.id)
		if err == nil {
			for weakRows.Next() {
				var tag, note string
				var severity int
				if weakRows.Scan(&tag, &severity, &note) == nil {
					fmt.Fprintf(&b, "- **%s**（严重度 %d）%s\n", tagLabel(tag), severity, note)
				}
			}
			weakRows.Close()
		}
		lessonRows, err := h.db.Query(`SELECT title, body FROM lessons WHERE session_id = ?`, s.id)
		if err == nil {
			for lessonRows.Next() {
				var title, body string
				if lessonRows.Scan(&title, &body) == nil {
					fmt.Fprintf(&b, "\n### %s\n\n%s\n", title, body)
				}
			}
			lessonRows.Close()
		}
		quizRows, err := h.db.Query(`SELECT prompt, answer, explanation FROM quizzes WHERE session_id = ?`, s.id)
		if err == nil {
			for quizRows.Next() {
				var prompt, answer, explanation string
				if quizRows.Scan(&prompt, &answer, &explanation) == nil {
					fmt.Fprintf(&b, "\n- 题目：%s\n  - 答案：%s\n  - 解析：%s\n", prompt, answer, explanation)
				}
			}
			quizRows.Close()
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// canonicalTag turns a label an agent wrote into the stable taxonomy key.
func canonicalTag(name string) string {
	if t, ok := tagForName(name); ok {
		return t.Key
	}
	return strings.TrimSpace(name)
}
