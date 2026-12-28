package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"transreader-go/internal/apperr"
	"transreader-go/internal/config"
)

// cliChunkList is the analysis block in a sentence the CLI writes. It is a
// named type so a compact sentence can leave it out.
type cliChunkList struct {
	Chunks []Chunk `json:"chunks"`
}

// cliSentence is the sentence shape of the CLI: the history's Sentence, with
// the grammar tree left out when the caller asked for a compact response.
type cliSentence struct {
	EN           string        `json:"en"`
	ZH           string        `json:"zh"`
	Structure    string        `json:"structure"`
	Tense        string        `json:"tense"`
	Tip          string        `json:"tip"`
	Uncertain    string        `json:"uncertain,omitempty"`
	Analysis     *cliChunkList `json:"analysis,omitempty"`
	Explanations []Explanation `json:"explanations,omitempty"`
}

func sentenceForCLI(s Sentence, compact bool) cliSentence {
	out := cliSentence{
		EN: s.EN, ZH: s.ZH, Structure: s.Structure, Tense: s.Tense, Tip: s.Tip,
		Uncertain: s.Uncertain, Explanations: s.Explanations,
	}
	if !compact {
		out.Analysis = &cliChunkList{Chunks: s.Analysis.Chunks}
	}
	return out
}

func sentencesForCLI(sentences []Sentence, compact bool) []cliSentence {
	out := make([]cliSentence, 0, len(sentences))
	for _, s := range sentences {
		out = append(out, sentenceForCLI(s, compact))
	}
	return out
}

// cmdTranslate translates text and records it in the history unless
// --no-save is given, so a skill can find what it translated last time.
func cmdTranslate(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("translate")
	mode := fs.String("mode", config.DisplayAnalyze, "analyze (translation with grammar) or translate (translation only)")
	file := fs.String("f", "", "read the text from a file, or - for stdin")
	timeout := fs.Int("timeout", 0, "seconds to wait for the provider")
	noSave := fs.Bool("no-save", false, "do not add the translation to the history")
	source := fs.String("source", "cli", "source app recorded with the history entry")
	compact := fs.Bool("compact", false, "leave out the grammar tree")
	engine := fs.String("engine", "", "ai, google, bing or deepl (default: as set in the app for the mode)")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	// "read" is the old name of what analyze shows now, kept so scripts
	// written for it still run.
	switch *mode {
	case config.DisplayTranslate, config.DisplayAnalyze, "read":
	default:
		return nil, nil, apperr.WithHint("usage", "--mode 只能是 translate 或 analyze", "")
	}
	if *engine != "" && *engine != config.EngineAI && !config.IsMachineEngine(*engine) {
		return nil, nil, apperr.WithHint("usage", "--engine 只能是 ai、google、bing 或 deepl", "")
	}

	text, err := readCLIText(fs.Args(), *file)
	if err != nil {
		return nil, nil, err
	}

	cfg := config.Load()
	// The CLI analyses unless told not to, whatever the app displays: the
	// skill that calls it reads the grammar, and 显示 is how the app's own
	// windows look.
	cfg.DisplayMode = config.NormalizeDisplayMode(*mode)
	if *engine != "" {
		cfg.SetActiveEngine(*engine)
	}
	switch {
	case cfg.UseDeepL() && len(cfg.DeepLKeys) == 0:
		return nil, nil, apperr.WithHint("no_api_key", "未配置 DeepL API Key",
			"在 TransReader 设置的「翻译引擎」里添加，或修改 "+config.Path())
	case !cfg.UsesMachine() && cfg.APIKey() == "":
		return nil, nil, apperr.WithHint("no_api_key",
			fmt.Sprintf("未配置 %s 的 API Key", cfg.ProviderInfo().Name),
			"在 TransReader 设置里填写，或修改 "+config.Path())
	}
	client, err := newChatClient(cfg)
	if err != nil {
		return nil, nil, apperr.WithHint("config", "代理设置无效："+err.Error(), "")
	}
	if *timeout <= 0 {
		*timeout = int(cfg.Timeout() / time.Second)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(*timeout)*time.Second)
	defer cancel()

	start := time.Now()
	sentences, err := translateText(ctx, cfg, client, text)
	elapsed := time.Since(start)
	var warnings []string
	var analysisErr *analysisError
	if errors.As(err, &analysisErr) && len(sentences) > 0 {
		warnings = append(warnings, analysisErr.Error())
		err = nil
	}
	if err != nil {
		return nil, nil, translateCLIError(err)
	}

	data := map[string]any{
		"at":         start.Format(time.RFC3339),
		"source":     *source,
		"provider":   cfg.ProviderName(),
		"model":      cfg.Model(),
		"elapsedMs":  elapsed.Milliseconds(),
		"sentences":  sentencesForCLI(sentences, *compact || cfg.TranslateOnly()),
		"characters": len([]rune(text)),
		"engine":     cfg.ActiveEngine(),
		"mode":       cfg.DisplayMode,
	}
	if cfg.UsesMachine() {
		if cfg.TranslateOnly() {
			// The engine alone translated: no model was asked.
			data["provider"], data["model"] = "", ""
		} else if !cfg.AIReady() {
			data["provider"], data["model"] = "", ""
			warnings = append(warnings, "AI 服务商未配置，只有"+config.EngineName(cfg.ActiveEngine())+"译文，没有语法分析")
		}
	}
	if cfg.UseDeepL() {
		uctx, ucancel := context.WithTimeout(context.Background(), 5*time.Second)
		deeplKeys.refresh(uctx, client, cfg.DeepLKeys, 0)
		ucancel()
		data["deepl"] = deeplUsageForCLI(deeplKeys.views(cfg.DeepLKeys))
	}
	if !*noSave {
		store, openErr := openHistory()
		if openErr != nil {
			warnings = append(warnings, "翻译完成，但历史库打不开："+openErr.Error())
		} else {
			id, saveErr := store.saveTranslation(start, sentences, *source, "", elapsed)
			_ = store.close()
			if saveErr != nil {
				warnings = append(warnings, "翻译完成，但写入历史失败："+saveErr.Error())
			} else {
				data["id"] = id
			}
		}
	}
	return data, warnings, nil
}

// cmdWord looks a word up with Youdao first, as the popup does.
func cmdWord(c *cliContext, args []string) (any, []string, error) {
	fs := c.flagSet("word")
	noSave := fs.Bool("no-save", false, "do not add the lookup to the history")
	youdaoOnly := fs.Bool("youdao-only", false, "do not fall back to the model")
	aiOnly := fs.Bool("ai-only", false, "skip Youdao")
	if err := c.parse(fs, args); err != nil {
		return nil, nil, err
	}
	if fs.NArg() != 1 {
		return nil, nil, apperr.WithHint("usage", "用法：transreader word <word>", "")
	}
	word := strings.TrimSpace(fs.Arg(0))
	if word == "" {
		return nil, nil, apperr.WithHint("usage", "单词为空", "")
	}
	if !wordRe.MatchString(word) {
		return nil, nil, apperr.WithHint("not_a_word", "这不是一个英文单词："+word, "句子请用 transreader translate")
	}

	cfg := config.Load()
	client, err := newChatClient(cfg)
	if err != nil {
		return nil, nil, apperr.WithHint("config", "代理设置无效："+err.Error(), "")
	}

	var result wordResult
	switch {
	case *aiOnly:
		result = aiLookup(context.Background(), cfg, client, word)
	case *youdaoOnly:
		if r, ok := youdaoLookup(context.Background(), cfg, word); ok {
			result = r
		} else {
			return nil, nil, apperr.New("not_found", "有道没有找到这个词：%s", word)
		}
	default:
		result = lookupWord(context.Background(), cfg, client, word)
	}
	if result.Error != "" {
		return nil, nil, apperr.WithHint("provider", result.Error, "检查 API Key、网络或代理设置")
	}

	at := time.Now()
	meanings := result.Meanings
	if meanings == nil {
		meanings = []wordMeaning{}
	}
	examples := result.Examples
	if examples == nil {
		examples = []wordExample{}
	}
	synonyms := result.Synonyms
	if synonyms == nil {
		synonyms = []string{}
	}
	relWords := result.RelWords
	if relWords == nil {
		relWords = []string{}
	}
	data := map[string]any{
		"at":        at.Format(time.RFC3339),
		"word":      result.Word,
		"phonetic":  result.Phonetic,
		"audio":     result.Audio,
		"meanings":  meanings,
		"examples":  examples,
		"synonyms":  synonyms,
		"rel_words": relWords,
		"source":    result.Source,
	}
	var warnings []string
	if !*noSave {
		store, openErr := openHistory()
		if openErr != nil {
			warnings = append(warnings, "查词完成，但历史库打不开："+openErr.Error())
		} else {
			saveErr := store.saveWordLookup(at, result, "cli", "")
			_ = store.close()
			if saveErr != nil {
				warnings = append(warnings, "查词完成，但写入历史失败："+saveErr.Error())
			}
		}
	}
	return data, warnings, nil
}

// deeplUsageForCLI is each DeepL key's usage, without the key.
func deeplUsageForCLI(views []deeplKeyView) []map[string]any {
	out := make([]map[string]any, 0, len(views))
	for _, v := range views {
		m := map[string]any{
			"key":       v.Mask,
			"free":      v.Free,
			"known":     v.Known,
			"exhausted": v.Exhausted,
			"invalid":   v.Invalid,
		}
		if v.Known {
			m["used"] = v.Count
			if v.Unlimited {
				m["unlimited"] = true
			} else {
				m["limit"] = v.Limit
				m["remaining"] = v.remaining()
			}
		}
		if v.Err != "" {
			m["error"] = v.Err
		}
		out = append(out, m)
	}
	return out
}

// readCLIText gets the text from the arguments, a file, or stdin.
func readCLIText(args []string, file string) (string, error) {
	var text string
	switch {
	case len(args) > 0:
		text = strings.Join(args, " ")
	case file == "-":
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
		if err != nil {
			return "", apperr.New("io", "读 stdin 失败：%s", err.Error())
		}
		text = string(data)
	case file != "":
		data, err := os.ReadFile(file)
		if err != nil {
			return "", apperr.New("io", "读文件失败：%s", err.Error())
		}
		text = string(data)
	default:
		stat, _ := os.Stdin.Stat()
		if stat != nil && stat.Mode()&os.ModeCharDevice == 0 {
			data, err := io.ReadAll(io.LimitReader(os.Stdin, 8<<20))
			if err != nil {
				return "", apperr.New("io", "读 stdin 失败：%s", err.Error())
			}
			text = string(data)
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", apperr.WithHint("usage", "没有要翻译的文本", `用法：transreader translate "text" 或 pbpaste | transreader translate -`)
	}
	return text, nil
}

func translateCLIError(err error) error {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return apperr.WithHint("timeout", "请求超时", "用 --timeout 增加等待时间")
	case errors.Is(err, context.Canceled):
		return apperr.New("canceled", "请求已取消")
	default:
		var ce *apperr.Error
		if errors.As(err, &ce) {
			return ce
		}
		return apperr.WithHint("provider", err.Error(), "检查 API Key、网络或服务商状态")
	}
}
