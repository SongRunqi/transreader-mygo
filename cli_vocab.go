package main

import (
	"strings"

	"transreader-go/internal/apperr"
	"transreader-go/internal/config"
)

var vocabCommands = map[string]commandFunc{
	"list":   cmdVocabList,
	"add":    cmdVocabAdd,
	"remove": cmdVocabRemove,
}

func cmdVocab(c *cliContext, args []string) (any, []string, error) {
	if len(args) == 0 {
		return cmdVocabList(c, args)
	}
	if fn, ok := vocabCommands[args[0]]; ok {
		return fn(c, args[1:])
	}
	return nil, nil, apperr.WithHint("usage", "未知子命令："+args[0], "可用：list, add, remove")
}

func cmdVocabList(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("vocab list")
	q := fs.String("q", "", "only words containing this text")
	limit := fs.Int("limit", 0, "how many words to return")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	cfg := config.Load()
	words := newVocab(cfg.VocabPath()).list()
	out := make([]vocabEntry, 0, len(words))
	for _, w := range words {
		if *q != "" && !strings.Contains(strings.ToLower(w.Word), strings.ToLower(*q)) {
			continue
		}
		out = append(out, w)
		if *limit > 0 && len(out) >= *limit {
			break
		}
	}
	return map[string]any{"total": len(words), "returned": len(out), "words": out}, nil, nil
}

func cmdVocabAdd(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("vocab add")
	zh := fs.String("zh", "", "Chinese meaning")
	pos := fs.String("pos", "", "part of speech")
	meaning := fs.String("meaning", "", "definition")
	context := fs.String("context", "", "the sentence it came from")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() != 1 {
		return nil, nil, apperr.WithHint("usage", `用法：transreader vocab add ubiquitous --zh "无处不在的"`, "")
	}
	word := strings.TrimSpace(fs.Arg(0))
	if word == "" {
		return nil, nil, apperr.WithHint("usage", "单词为空", "")
	}
	cfg := config.Load()
	added, err := newVocab(cfg.VocabPath()).add(vocabEntry{
		Word: word, ZH: *zh, Pos: *pos, Meaning: *meaning, Context: *context,
	})
	if err != nil {
		return nil, nil, apperr.WithHint("io", "写入词库失败："+err.Error(), "")
	}
	var warnings []string
	if !added {
		warnings = append(warnings, "词库里已经有这个词："+word)
	}
	return map[string]any{"word": word, "added": added, "path": cfg.VocabPath()}, warnings, nil
}

func cmdVocabRemove(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("vocab remove")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() != 1 {
		return nil, nil, apperr.WithHint("usage", "用法：transreader vocab remove <word>", "")
	}
	word := strings.TrimSpace(fs.Arg(0))
	cfg := config.Load()
	removed, err := newVocab(cfg.VocabPath()).remove(word)
	if err != nil {
		return nil, nil, apperr.WithHint("io", "写入词库失败："+err.Error(), "")
	}
	if !removed {
		return nil, nil, apperr.New("not_found", "词库里没有这个词：%s", word)
	}
	return map[string]any{"word": word, "removed": true, "path": cfg.VocabPath()}, nil, nil
}
