package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"transreader-go/internal/apperr"
)

var learnCommands = map[string]commandFunc{
	"save":   cmdLearnSave,
	"due":    cmdLearnDue,
	"answer": cmdLearnAnswer,
	"weak":   cmdLearnWeak,
	"list":   cmdLearnList,
	"export": cmdLearnExport,
	"delete": cmdLearnDelete,
}

func cmdLearn(c *cliContext, args []string) (any, []string, error) {
	if len(args) == 0 {
		return nil, nil, apperr.WithHint("usage", "缺少子命令",
			"可用：save, due, answer, weak, list, export, delete")
	}
	fn, ok := learnCommands[args[0]]
	if !ok {
		return nil, nil, apperr.WithHint("usage", "未知子命令："+args[0],
			"可用：save, due, answer, weak, list, export, delete")
	}
	return fn(c, args[1:])
}

func cmdLearnSave(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn save")
	file := fs.String("f", "-", "read the bundle from a file, or - for stdin")
	dryRun := fs.Bool("dry-run", false, "validate without saving")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	raw, err := readBundle(*file)
	if err != nil {
		return nil, nil, err
	}
	var bundle studyBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return nil, nil, apperr.WithHint("usage", "学习记录不是合法 JSON："+err.Error(),
			"字段见 references/cli.md 的 learn save 一节")
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	if err := store.validateStudy(bundle); err != nil {
		return nil, nil, err
	}
	if *dryRun {
		return map[string]any{
			"valid": true, "weakPoints": len(bundle.WeakPoints),
			"lessons": boolInt(bundle.Lesson != nil), "quizzes": len(bundle.Quizzes),
		}, nil, nil
	}
	ids, err := store.saveStudy(bundle, raw, time.Now())
	if err != nil {
		return nil, nil, apperr.WithHint("db", "保存学习记录失败："+err.Error(), "")
	}
	return ids, nil, nil
}

func readBundle(file string) ([]byte, error) {
	var data []byte
	var err error
	switch strings.TrimSpace(file) {
	case "-", "":
		data, err = io.ReadAll(io.LimitReader(os.Stdin, 4<<20))
	default:
		data, err = os.ReadFile(file)
	}
	if err != nil {
		return nil, apperr.New("io", "读学习记录失败：%s", err.Error())
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, apperr.WithHint("usage", "学习记录为空", "用 -f session.json 或从 stdin 传入 JSON")
	}
	return data, nil
}

func cmdLearnDue(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn due")
	limit := fs.Int("limit", 10, "how many quizzes to return")
	tag := fs.String("tag", "", "only quizzes for this grammar tag")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	quizzes, err := store.dueQuizzes(now, *limit*5)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "读练习失败："+err.Error(), "")
	}
	out := []map[string]any{}
	for _, q := range quizzes {
		if *tag != "" && q.Tag != *tag {
			continue
		}
		if len(out) >= *limit {
			break
		}
		// The answer and the explanation stay out: a quiz leaks nothing before
		// the reader has answered it.
		options := q.Options
		if options == nil {
			options = []string{}
		}
		out = append(out, map[string]any{
			"id": q.ID, "tag": q.Tag, "label": tagLabel(q.Tag), "type": q.Type,
			"prompt": q.Prompt, "options": options, "difficulty": q.Difficulty,
			"dueAt": q.DueAt.Format("2006-01-02"), "sourceSentenceId": q.SourceSentenceID,
		})
	}
	return map[string]any{"total": len(out), "quizzes": out}, nil, nil
}

func cmdLearnAnswer(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn answer")
	answer := fs.String("answer", "", "the answer the reader gave")
	correctFlag := fs.String("correct", "", "true or false, when the type needs the agent to grade")
	feedback := fs.String("feedback", "", "what to tell the reader")
	// The id comes before the flags in the documented form
	// (learn answer 21 --answer B); flag.Parse stops at it, so take it off
	// first.
	var id int64
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		var err error
		id, err = strconv.ParseInt(args[0], 10, 64)
		if err != nil || id <= 0 {
			return nil, nil, apperr.WithHint("usage", "quizId 必须是正整数", "")
		}
		args = args[1:]
	}
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() == 1 && id == 0 {
		parsed, parseErr := strconv.ParseInt(fs.Arg(0), 10, 64)
		if parseErr == nil && parsed > 0 {
			id = parsed
		} else {
			return nil, nil, apperr.WithHint("usage", "quizId 必须是正整数", "")
		}
	} else if fs.NArg() != 0 {
		return nil, nil, apperr.WithHint("usage", "多余的参数："+strings.Join(fs.Args(), " "), "")
	}
	if id <= 0 {
		return nil, nil, apperr.WithHint("usage", "用法：transreader learn answer <quizId> --answer B", "")
	}
	if strings.TrimSpace(*answer) == "" {
		return nil, nil, apperr.WithHint("usage", "缺少 --answer", "")
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	q, err := store.quizByID(id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, apperr.New("not_found", "没有这道题：%d", id)
		}
		return nil, nil, apperr.WithHint("db", "读练习失败："+err.Error(), "")
	}
	correct, automatic := gradeQuiz(q, *answer)
	if !automatic {
		switch strings.ToLower(strings.TrimSpace(*correctFlag)) {
		case "true":
			correct = true
		case "false":
			correct = false
		default:
			return nil, nil, apperr.WithHint("usage",
				"这种题需要 Agent 判断：加 --correct true|false --feedback \"...\"",
				"答案会在返回里给出，便于解释")
		}
	} else if *correctFlag != "" {
		// An explicit grade wins over the automatic one for fill answers that
		// accept a paraphrase.
		if v, err := strconv.ParseBool(*correctFlag); err == nil {
			correct = v
		}
	}
	now := time.Now()
	interval, due, err := store.recordAnswer(q, *answer, *feedback, correct, now)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "保存作答失败："+err.Error(), "")
	}
	return map[string]any{
		"quizId": q.ID, "correct": correct, "answer": *answer,
		"correctAnswer": q.Answer, "explanation": q.Explanation,
		"feedback": *feedback, "streak": streakAfter(q, correct),
		"intervalDays": interval, "nextDue": due.Format("2006-01-02"),
	}, nil, nil
}

func streakAfter(q storedQuiz, correct bool) int {
	if correct {
		return q.Streak + 1
	}
	return 0
}

func cmdLearnWeak(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn weak")
	limit := fs.Int("limit", 20, "how many weak points to return")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	rows, err := store.weakPoints(*limit)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "读薄弱点失败："+err.Error(), "")
	}
	out := make([]map[string]any, 0, len(rows))
	for _, w := range rows {
		accuracy := 0.0
		if w.Attempts > 0 {
			accuracy = float64(w.Correct) / float64(w.Attempts)
		}
		out = append(out, map[string]any{
			"id": w.ID, "tag": w.Tag, "label": tagLabel(w.Tag), "severity": w.Severity,
			"confidence": w.Confidence, "status": w.Status, "note": w.Note,
			"evidence": json.RawMessage(defaultJSON(w.Evidence)),
			"attempts": w.Attempts, "accuracy": accuracy,
			"updatedAt": w.At.Format(time.RFC3339),
		})
	}
	var warnings []string
	if len(out) == 0 {
		warnings = append(warnings, "还没有诊断记录：先跑 history digest，再让 Agent 用 learn save 写入")
	}
	return map[string]any{"total": len(out), "weakPoints": out}, warnings, nil
}

func defaultJSON(s string) string {
	if strings.TrimSpace(s) == "" {
		return "{}"
	}
	return s
}

func cmdLearnList(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn list")
	limit := fs.Int("limit", 20, "how many sessions to return")
	kind := fs.String("kind", "", "only sessions of this kind")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	rows, err := store.recentStudySessions(*limit * 2)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "读学习记录失败："+err.Error(), "")
	}
	out := make([]map[string]any, 0, len(rows))
	for _, s := range rows {
		if *kind != "" && s.Kind != *kind {
			continue
		}
		if len(out) >= *limit {
			break
		}
		out = append(out, map[string]any{
			"id": s.ID, "at": s.At.Format(time.RFC3339), "kind": s.Kind,
			"summary": s.Summary, "model": s.Model, "tags": s.Tags,
			"weakPoints": s.WeakCount, "quizzes": s.QuizCount,
		})
	}
	return map[string]any{"total": len(out), "sessions": out}, nil, nil
}

func cmdLearnExport(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn export")
	format := fs.String("format", "md", "md or json")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	switch *format {
	case "md", "markdown":
		content, err := store.exportStudy()
		if err != nil {
			return nil, nil, apperr.WithHint("db", "导出失败："+err.Error(), "")
		}
		return map[string]any{"format": "md", "content": content}, nil, nil
	case "json":
		rows, err := store.recentStudySessions(1000)
		if err != nil {
			return nil, nil, apperr.WithHint("db", "导出失败："+err.Error(), "")
		}
		return map[string]any{"format": "json", "sessions": rows}, nil, nil
	default:
		return nil, nil, apperr.WithHint("usage", "--format 只能是 md 或 json", "")
	}
}

func cmdLearnDelete(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("learn delete")
	session := fs.Int64("session", 0, "the session id to delete")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if *session <= 0 {
		return nil, nil, apperr.WithHint("usage", "缺少 --session <id>", "用 transreader learn list 查看")
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	if err := store.deleteStudySession(*session); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, apperr.New("not_found", "没有这条学习记录：%d", *session)
		}
		return nil, nil, apperr.WithHint("db", "删除失败："+err.Error(), "")
	}
	return map[string]any{"deleted": *session}, nil, nil
}
