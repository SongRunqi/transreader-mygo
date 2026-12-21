package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"transreader-go/internal/apperr"
)

var historyCommands = map[string]commandFunc{
	"sentences": cmdHistorySentences,
	"words":     cmdHistoryWords,
	"writing":   cmdHistoryWriting,
	"digest":    cmdHistoryDigest,
	"search":    cmdHistorySearch,
}

func cmdHistory(c *cliContext, args []string) (any, []string, error) {
	if len(args) == 0 {
		return cmdHistorySentences(c, args)
	}
	if fn, ok := historyCommands[args[0]]; ok {
		return fn(c, args[1:])
	}
	return nil, nil, apperr.WithHint("usage", "未知子命令："+args[0],
		"可用：sentences, words, writing, digest, search")
}

// parseSince accepts 7d, 12h, 90m, a date, or an RFC3339 time.
func parseSince(value string, now time.Time) (time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return time.Time{}, nil
	}
	if n, err := strconv.Atoi(value); err == nil {
		return now.AddDate(0, 0, -n), nil
	}
	if strings.HasSuffix(value, "d") || strings.HasSuffix(value, "h") || strings.HasSuffix(value, "m") {
		unit := value[len(value)-1]
		n, err := strconv.Atoi(value[:len(value)-1])
		if err != nil || n < 0 {
			return time.Time{}, apperr.WithHint("usage", "时间范围写法不对："+value, "例如 7d、24h、2026-11-01")
		}
		switch unit {
		case 'd':
			return now.AddDate(0, 0, -n), nil
		case 'h':
			return now.Add(-time.Duration(n) * time.Hour), nil
		default:
			return now.Add(-time.Duration(n) * time.Minute), nil
		}
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		if t, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, apperr.WithHint("usage", "时间范围写法不对："+value, "例如 7d、24h、2026-11-01")
}

func cmdHistorySentences(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("history sentences")
	limit := fs.Int("limit", 20, "how many sentences to return")
	since := fs.String("since", "", "start of the range, such as 7d or 2026-11-01")
	until := fs.String("until", "", "end of the range")
	app := fs.String("app", "", "only entries from this app")
	q := fs.String("q", "", "only sentences containing this text")
	id := fs.Int64("id", 0, "read one translation by its history id")
	tag := fs.String("tag", "", "only sentences touching this grammar tag")
	full := fs.Bool("full", false, "include the grammar tree")
	fields := fs.String("fields", "", "comma-separated fields to return")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	from, err := parseSince(*since, now)
	if err != nil {
		return nil, nil, err
	}
	to, err := parseSince(*until, now)
	if err != nil {
		return nil, nil, err
	}
	if *tag != "" {
		if _, ok := tagForName(*tag); !ok {
			return nil, nil, apperr.WithHint("usage", "未知语法标签："+*tag, "运行 transreader history digest 查看标签")
		}
	}

	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()

	out := []map[string]any{}
	if *id > 0 {
		row, err := store.translationByID(*id)
		if err != nil {
			if err == sql.ErrNoRows {
				return nil, nil, apperr.New("not_found", "没有这条历史记录：%d", *id)
			}
			return nil, nil, apperr.WithHint("db", "读历史失败："+err.Error(), "")
		}
		withAnalysis := *full || strings.TrimSpace(*fields) == ""
		for i, s := range row.Sentences {
			out = append(out, historySentenceMap(row, i, s, withAnalysis, *fields))
		}
		return map[string]any{"total": len(out), "returned": len(out), "sentences": out}, nil, nil
	}

	rows, err := store.translationsFiltered(from, to, 5000, *q)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "读历史失败："+err.Error(), "")
	}
	var warnings []string
	truncated := len(rows) == 5000
	total := 0
	for _, row := range rows {
		if *app != "" && !strings.EqualFold(row.App, *app) {
			continue
		}
		for i, s := range row.Sentences {
			if *tag != "" && !containsKey(sentenceTagKeys(s), *tag) {
				continue
			}
			total++
			if len(out) < *limit {
				out = append(out, historySentenceMap(row, i, s, *full, *fields))
			}
		}
	}
	if truncated {
		warnings = append(warnings, "只扫描了最近 5000 条翻译；用 --since 缩小范围")
	}
	return map[string]any{"total": total, "returned": len(out), "sentences": out}, warnings, nil
}

// historySentenceMap shapes one sentence for the CLI, honouring --fields.
func historySentenceMap(row translationRow, index int, s Sentence, full bool, fields string) map[string]any {
	m := map[string]any{
		"id":            row.ID,
		"sentenceIndex": index,
		"at":            row.At.Format(time.RFC3339),
		"en":            s.EN,
		"zh":            s.ZH,
		"structure":     s.Structure,
		"tense":         s.Tense,
		"tip":           s.Tip,
	}
	if row.App != "" {
		m["sourceApp"] = row.App
	}
	if row.URL != "" {
		m["sourceUrl"] = row.URL
	}
	if full {
		m["analysis"] = map[string]any{"chunks": s.Analysis.Chunks}
	}
	if len(s.Explanations) > 0 {
		m["explanations"] = s.Explanations
	}
	if strings.TrimSpace(fields) == "" {
		return m
	}
	wanted := map[string]bool{}
	for _, f := range strings.Split(fields, ",") {
		wanted[strings.TrimSpace(f)] = true
	}
	filtered := map[string]any{}
	for k, v := range m {
		if wanted[k] {
			filtered[k] = v
		}
	}
	// The id is what the skill quotes, so it stays available unless the caller
	// explicitly left it out.
	if _, ok := filtered["id"]; !ok {
		if _, asked := wanted["id"]; !asked {
			filtered["id"] = row.ID
		}
	}
	return filtered
}

func cmdHistoryWords(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("history words")
	limit := fs.Int("limit", 50, "how many words to return")
	since := fs.String("since", "", "start of the range")
	until := fs.String("until", "", "end of the range")
	q := fs.String("q", "", "only words containing this text")
	minCount := fs.Int("min-count", 1, "only words looked up at least this often")
	all := fs.Bool("all", false, "return every lookup instead of one row per word")
	_ = fs.Bool("unique", true, "one row per word (the default)")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	from, err := parseSince(*since, now)
	if err != nil {
		return nil, nil, err
	}
	to, err := parseSince(*until, now)
	if err != nil {
		return nil, nil, err
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	rows, err := store.wordLookupsFiltered(from, to, 5000, *q)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "读历史失败："+err.Error(), "")
	}

	if *all {
		out := make([]map[string]any, 0, len(rows))
		for _, r := range rows {
			if len(out) >= *limit {
				break
			}
			var parsed wordResult
			_ = json.Unmarshal([]byte(r.Raw), &parsed)
			out = append(out, map[string]any{
				"id": r.ID, "at": r.At.Format(time.RFC3339), "word": r.Word,
				"phonetic": parsed.Phonetic, "meanings": parsed.Meanings,
				"sourceApp": r.App, "sourceUrl": r.URL,
			})
		}
		return map[string]any{"total": len(rows), "returned": len(out), "lookups": out}, nil, nil
	}

	type agg struct {
		word     digestWord
		phonetic string
		meanings []wordMeaning
		ids      []int64
	}
	byWord := map[string]*agg{}
	for _, r := range rows {
		key := lowerWord(r.Word)
		a := byWord[key]
		if a == nil {
			a = &agg{word: digestWord{Word: r.Word}}
			byWord[key] = a
		}
		a.word.Count++
		seen := r.At.Format("2006-01-02")
		if a.word.LastSeen == "" || seen > a.word.LastSeen {
			a.word.LastSeen = seen
			var parsed wordResult
			if json.Unmarshal([]byte(r.Raw), &parsed) == nil {
				a.phonetic = parsed.Phonetic
				a.meanings = parsed.Meanings
			}
		}
		if len(a.ids) < 50 {
			a.ids = append(a.ids, r.ID)
		}
	}
	words := []map[string]any{}
	for _, a := range byWord {
		if a.word.Count < *minCount {
			continue
		}
		words = append(words, map[string]any{
			"word": a.word.Word, "count": a.word.Count, "lastSeen": a.word.LastSeen,
			"phonetic": a.phonetic, "meanings": a.meanings, "lookupIds": a.ids,
		})
	}
	sort.Slice(words, func(i, j int) bool {
		ci, _ := words[i]["count"].(int)
		cj, _ := words[j]["count"].(int)
		if ci != cj {
			return ci > cj
		}
		return fmt.Sprint(words[i]["word"]) < fmt.Sprint(words[j]["word"])
	})
	total := len(words)
	if len(words) > *limit {
		words = words[:*limit]
	}
	return map[string]any{"total": total, "returned": len(words), "words": words}, nil, nil
}

func cmdHistoryWriting(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("history writing")
	limit := fs.Int("limit", 50, "how many corrections to return")
	since := fs.String("since", "", "start of the range")
	until := fs.String("until", "", "end of the range")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	now := time.Now()
	from, err := parseSince(*since, now)
	if err != nil {
		return nil, nil, err
	}
	to, err := parseSince(*until, now)
	if err != nil {
		return nil, nil, err
	}
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	rows, err := store.writingReviewsFiltered(from, to, *limit)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "读历史失败："+err.Error(), "")
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		out = append(out, map[string]any{
			"id": r.ID, "at": r.At.Format(time.RFC3339), "original": r.Original,
			"corrected": r.Corrected, "notes": r.Notes, "sourceApp": r.App,
		})
	}
	var warnings []string
	if len(out) == 0 {
		warnings = append(warnings, "还没有写作纠错记录：在设置里开启 writing_review_enabled 后，写作辅助会保存修改")
	}
	return map[string]any{"total": len(out), "corrections": out}, warnings, nil
}

func cmdHistoryDigest(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("history digest")
	days := fs.Int("days", 30, "how many days to aggregate")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if *days <= 0 {
		return nil, nil, apperr.WithHint("usage", "--days 必须大于 0", "")
	}
	now := time.Now()
	from := now.AddDate(0, 0, -*days)
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	d, err := store.buildDigest(from, now.Add(time.Minute), *days)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "统计历史失败："+err.Error(), "")
	}
	return d, nil, nil
}

func cmdHistorySearch(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("history search")
	limit := fs.Int("limit", 20, "how many results per kind")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() != 1 {
		return nil, nil, apperr.WithHint("usage", "用法：transreader history search <text>", "")
	}
	q := strings.TrimSpace(fs.Arg(0))
	store, err := openHistory()
	if err != nil {
		return nil, nil, apperr.WithHint("db", "历史库打不开："+err.Error(), "")
	}
	defer store.close()
	rows, err := store.translationsFiltered(time.Time{}, time.Time{}, 200, q)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "搜索失败："+err.Error(), "")
	}
	sentences := []map[string]any{}
	for _, row := range rows {
		for i, s := range row.Sentences {
			if !strings.Contains(strings.ToLower(s.EN), strings.ToLower(q)) &&
				!strings.Contains(s.ZH, q) {
				continue
			}
			if len(sentences) >= *limit {
				break
			}
			sentences = append(sentences, historySentenceMap(row, i, s, false, ""))
		}
	}
	words, err := store.wordLookupsFiltered(time.Time{}, time.Time{}, *limit, q)
	if err != nil {
		return nil, nil, apperr.WithHint("db", "搜索失败："+err.Error(), "")
	}
	wordOut := make([]map[string]any, 0, len(words))
	for _, w := range words {
		var parsed wordResult
		_ = json.Unmarshal([]byte(w.Raw), &parsed)
		wordOut = append(wordOut, map[string]any{
			"id": w.ID, "at": w.At.Format(time.RFC3339), "word": w.Word,
			"phonetic": parsed.Phonetic, "meanings": parsed.Meanings,
		})
	}
	return map[string]any{"query": q, "sentences": sentences, "words": wordOut}, nil, nil
}
