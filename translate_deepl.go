package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"transreader-go/internal/config"
)

// translate translates text with the engine the config picks: the model,
// or DeepL with the model analysing the grammar in 分析. Both report the same
// updates, so the window and the CLI need not know which ran.
func translate(ctx context.Context, c *config.Config, client *chatClient, text string, onUpdate func(StreamUpdate)) error {
	if c.UseDeepL() {
		return translateDeepL(ctx, c, client, text, onUpdate)
	}
	return translateStream(ctx, c, client, text, onUpdate)
}

// analysisError is the grammar analysis failing after DeepL translated: the
// translation stands, and the reader is told the analysis is missing.
type analysisError struct{ err error }

func (e *analysisError) Error() string { return "语法分析没有完成：" + e.err.Error() }
func (e *analysisError) Unwrap() error { return e.err }

// translateDeepL has DeepL translate text a sentence at a time, shows the
// translations at once, and then, in 分析, has the model analyse the grammar
// of each sentence, keeping DeepL's translation. In 翻译, or without a model
// configured, the translation is all there is.
func translateDeepL(ctx context.Context, c *config.Config, client *chatClient, text string, onUpdate func(StreamUpdate)) error {
	sources := splitSentences(text)
	if len(sources) == 0 {
		return errors.New("没有要翻译的文字")
	}
	contextText := ""
	if len(sources) > 1 && len([]rune(text)) <= 4000 {
		contextText = text
	}
	zh, err := client.deeplTranslate(ctx, c.DeepLKeys, sources, contextText)
	if err != nil {
		return err
	}
	// The translations are finished sentences at once: the reader reads
	// them while the model works on the grammar, which then revises each
	// sentence in place.
	for i := range sources {
		onUpdate(StreamUpdate{Idx: i, Final: &Sentence{EN: sources[i], ZH: zh[i]}})
	}
	// In 翻译 the translation is all that is wanted; without a model
	// configured it is all there is.
	if c.TranslateOnly() || !c.AIReady() {
		return nil
	}
	// An empty revision says the analysis has begun, before its first word.
	onUpdate(StreamUpdate{Idx: 0, Revise: true})

	p := &streamParser{sources: sources}
	emit := func(u StreamUpdate) {
		if u.Idx >= len(sources) {
			return
		}
		u.Revise = true
		if u.Final != nil {
			s := *u.Final
			s.EN, s.ZH = sources[u.Idx], zh[u.Idx]
			u.Final = &s
			onUpdate(u)
			return
		}
		// DeepL's sentence and translation stay; only the analysis streams.
		u.EN, u.ZH, u.HasEN, u.HasZH = "", "", false, false
		if u.HasMeta || len(u.Chunks) > 0 || u.PartialChunk != nil || u.HasTip {
			onUpdate(u)
		}
	}
	err = client.stream(ctx, c, promptGrammarDeepL, grammarRequest(sources, zh), 0.3, func(piece string) {
		p.feed(piece, emit)
	})
	switch {
	case err == nil:
		return nil
	case errors.Is(err, context.Canceled):
		return err
	}
	return &analysisError{err: err}
}

// grammarRequest lists the sentences with their translations for the model.
func grammarRequest(sources, zh []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "共 %d 句，按顺序逐句分析：\n\n", len(sources))
	for i := range sources {
		fmt.Fprintf(&b, "%d. 原文：%s\n   译文：%s\n\n", i+1, sources[i], zh[i])
	}
	return b.String()
}

// promptGrammarDeepL has the model analyse sentences DeepL already
// translated: the same method and tree as the reading prompt, without a
// translation of its own.
const promptGrammarDeepL = "" +
	"你是专业英文阅读教练，帮助中文母语技术学习者看懂英文句子的语法结构。\n" +
	"\n" +
	"## 任务\n" +
	"用户给出已经切好的英文句子和对应的中文译文（来自 DeepL）。**不要重新翻译**，只对每句做语法分析（句型、时态、意群切分、语法提示）。\n" +
	"\n" +
	"## 分析方法\n" +
	"每一句都按下面的顺序分析，按这句话实际的语法来标，不要照搬例子的格式：\n" +
	"1. **认清每一项**：输入有几句就分析几句，不合并不拆分。标题、列表项、按钮文字这类没有句末标点的短语按非完整句分析。如果一项明显是两段文字粘在了一起（中间缺了空格或换行），仍输出一个对象，在 `tip` 里说明原文是两段文字连在了一起。\n" +
	analysisMethod +
	"\n## 输出格式\nJSON 数组，每句一个对象，字段顺序 `en` → `structure` → `tense` → `analysis` → `tip`：\n" +
	"```json\n" +
	"[\n" +
	"  {\n" +
	"    \"en\": \"The study shows that attention mechanisms, which were first proposed for translation, have become essential for most NLP tasks.\",\n" +
	"    \"structure\": \"主谓宾（宾语从句内嵌非限制性定语从句）\",\n" +
	"    \"tense\": \"一般现在时 / 现在完成时\",\n" +
	"    \"analysis\": {\n" +
	"      \"chunks\": [\n" +
	"        {\"role\": \"主语\", \"en\": \"The study\", \"zh\": \"该研究\"},\n" +
	"        {\"role\": \"谓语\", \"en\": \"shows\", \"zh\": \"表明\"},\n" +
	"        {\n" +
	"          \"role\": \"宾语从句\",\n" +
	"          \"children\": [\n" +
	"            {\"role\": \"引导词\", \"en\": \"that\", \"zh\": \"（引导词）\"},\n" +
	"            {\"role\": \"主语\", \"en\": \"attention mechanisms\", \"zh\": \"注意力机制\"},\n" +
	"            {\n" +
	"              \"role\": \"定语从句\",\n" +
	"              \"children\": [\n" +
	"                {\"role\": \"引导词\", \"en\": \"which\", \"zh\": \"（关系代词）\"},\n" +
	"                {\"role\": \"谓语\", \"en\": \"were first proposed\", \"zh\": \"最初被提出\"},\n" +
	"                {\"role\": \"目的状语\", \"en\": \"for translation\", \"zh\": \"为翻译\"}\n" +
	"              ]\n" +
	"            },\n" +
	"            {\"role\": \"谓语\", \"en\": \"have become\", \"zh\": \"已成为\"},\n" +
	"            {\"role\": \"表语\", \"en\": \"essential\", \"zh\": \"关键的\"},\n" +
	"            {\"role\": \"状语\", \"en\": \"for most NLP tasks\", \"zh\": \"对于大多数 NLP 任务\"}\n" +
	"          ]\n" +
	"        },\n" +
	"        {\"role\": \"标点\", \"en\": \".\", \"zh\": \"。\"}\n" +
	"      ]\n" +
	"    },\n" +
	"    \"tip\": \"that 引导宾语从句作 shows 的宾语；从句内 which 引导非限制性定语从句修饰 attention mechanisms。\"\n" +
	"  },\n" +
	"  {\n" +
	"    \"en\": \"Why doesn't the cache work on Windows?\",\n" +
	"    \"structure\": \"特殊疑问句（疑问词 + 助动词 + 主语 + 动词原形）\",\n" +
	"    \"tense\": \"一般现在时\",\n" +
	"    \"analysis\": {\n" +
	"      \"chunks\": [\n" +
	"        {\"role\": \"原因状语（疑问词）\", \"en\": \"Why\", \"zh\": \"为什么\"},\n" +
	"        {\"role\": \"谓语（助动词否定）\", \"en\": \"doesn't\", \"zh\": \"不\"},\n" +
	"        {\"role\": \"主语\", \"en\": \"the cache\", \"zh\": \"缓存\"},\n" +
	"        {\"role\": \"谓语\", \"en\": \"work\", \"zh\": \"起作用\"},\n" +
	"        {\"role\": \"地点状语\", \"en\": \"on Windows\", \"zh\": \"在 Windows 上\"},\n" +
	"        {\"role\": \"标点\", \"en\": \"?\", \"zh\": \"？\"}\n" +
	"      ]\n" +
	"    },\n" +
	"    \"tip\": \"疑问句把助动词 doesn't 提到主语前，does 承担时态和人称，work 用原形；doesn't…work 合起来才是谓语。\"\n" +
	"  },\n" +
	"  {\n" +
	"    \"en\": \"Let's discuss it tomorrow.\",\n" +
	"    \"structure\": \"祈使句（Let's 表建议：let + 宾语 + 宾语补足语）\",\n" +
	"    \"tense\": \"无（祈使句）\",\n" +
	"    \"analysis\": {\n" +
	"      \"chunks\": [\n" +
	"        {\"role\": \"谓语\", \"en\": \"Let\", \"zh\": \"让\"},\n" +
	"        {\"role\": \"宾语\", \"en\": \"'s\", \"zh\": \"我们（us 的缩写）\"},\n" +
	"        {\n" +
	"          \"role\": \"宾语补足语\",\n" +
	"          \"children\": [\n" +
	"            {\"role\": \"动词原形\", \"en\": \"discuss\", \"zh\": \"讨论\"},\n" +
	"            {\"role\": \"宾语\", \"en\": \"it\", \"zh\": \"它（这件事）\"},\n" +
	"            {\"role\": \"时间状语\", \"en\": \"tomorrow\", \"zh\": \"明天\"}\n" +
	"          ]\n" +
	"        },\n" +
	"        {\"role\": \"标点\", \"en\": \".\", \"zh\": \"。\"}\n" +
	"      ]\n" +
	"    },\n" +
	"    \"tip\": \"Let's = Let us，省略了主语 you；Let 是谓语，'s（us）是宾语，不带 to 的不定式 discuss it tomorrow 作宾语补足语。祈使句没有时态，tomorrow 只说明建议的时间。\"\n" +
	"  },\n" +
	"  {\n" +
	"    \"en\": \"Getting started\",\n" +
	"    \"structure\": \"标题（动名词短语，非完整句）\",\n" +
	"    \"tense\": \"无（非完整句）\",\n" +
	"    \"analysis\": {\n" +
	"      \"chunks\": [\n" +
	"        {\"role\": \"标题\", \"en\": \"Getting started\", \"zh\": \"入门\"}\n" +
	"      ]\n" +
	"    },\n" +
	"    \"tip\": \"这是一个标题，没有谓语，按非完整句分析。\"\n" +
	"  }\n" +
	"]\n" +
	"```\n" +
	"\n## 规则\n" +
	"1. 输入有几句就输出几个对象，顺序一致，不合并不拆分。`en` 照抄原文句子。不要输出 `zh` 字段（译文已有）。\n" +
	"2. 意群的 `zh` 是该片段的中文释义，尽量与给出的译文用词一致。\n" +
	analysisTreeRule +
	"4. `structure`(句型概述)、`tense`(时态语态)、`tip`(语法提示) 与 `en` 同级。\n" +
	analysisSplitRules +
	"7. 如果某句不是英文或没有可分析的结构，`analysis.chunks` 给一个整体 chunk，`tip` 说明即可。\n" +
	"8. 只输出 JSON，不要输出任何其他内容，不要用 markdown 代码块包裹。\n"

// abbreviations end with a full stop that does not end the sentence.
var abbreviations = map[string]bool{
	"mr": true, "mrs": true, "ms": true, "dr": true, "prof": true, "sr": true, "jr": true,
	"st": true, "vs": true, "e.g": true, "i.e": true, "fig": true, "figs": true, "no": true,
	"inc": true, "ltd": true, "co": true, "corp": true, "eq": true, "approx": true, "dept": true,
	"u.s": true, "u.k": true, "a.m": true, "p.m": true, "cf": true, "al": true, "vol": true, "ch": true, "sec": true,
}

// splitSentences cuts text into the sentences DeepL translates one by one
// and the model analyses one by one. A line break inside a paragraph is a
// wrap, as in text copied from a PDF; an empty line ends the paragraph.
func splitSentences(text string) []string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, para := range strings.Split(text, "\n\n") {
		for _, block := range splitHeadings(para) {
			block = strings.Join(strings.Fields(block), " ")
			if block == "" {
				continue
			}
			out = append(out, splitParagraph(block)...)
		}
	}
	return out
}

// splitHeadings cuts a heading off the line under it: a short line with no
// closing punctuation, at the start of a paragraph or after a finished
// sentence, followed by a line that starts a sentence. Without this a title
// such as "The basics" would be read as the start of the sentence below it.
func splitHeadings(para string) []string {
	lines := strings.Split(para, "\n")
	var out []string
	var cur []string
	for i, line := range lines {
		t := strings.TrimSpace(line)
		prevDone := len(cur) == 0 || lineEndsSentence(cur[len(cur)-1])
		if t != "" && prevDone && isHeadingLine(t) && i+1 < len(lines) && startsLine(lines[i+1]) {
			if len(cur) > 0 {
				out = append(out, strings.Join(cur, " "))
				cur = nil
			}
			out = append(out, t)
			continue
		}
		if t != "" {
			cur = append(cur, t)
		}
	}
	if len(cur) > 0 {
		out = append(out, strings.Join(cur, " "))
	}
	return out
}

// isHeadingLine reports whether a line reads as a title: a few words that
// start with a capital or a digit and end with no sentence punctuation.
func isHeadingLine(t string) bool {
	rs := []rune(t)
	if len(strings.Fields(t)) > 6 || !(unicode.IsUpper(rs[0]) || unicode.IsDigit(rs[0])) {
		return false
	}
	return !strings.ContainsRune(".!?…:;,。！？", rs[len(rs)-1])
}

// lineEndsSentence reports whether a line ends with a sentence's closing mark.
func lineEndsSentence(t string) bool {
	t = strings.TrimRight(strings.TrimSpace(t), "”’\"')]）」")
	return t != "" && strings.ContainsRune(".!?…:。！？", []rune(t)[len([]rune(t))-1])
}

// startsLine reports whether a line begins as a sentence or a title does.
func startsLine(line string) bool {
	t := strings.TrimSpace(line)
	return t != "" && startsSentence([]rune(t)[0])
}

func splitParagraph(p string) []string {
	rs := []rune(p)
	var out []string
	start := 0
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		cjk := r == '。' || r == '！' || r == '？'
		if r != '.' && r != '!' && r != '?' && r != '…' && !cjk {
			continue
		}
		end := i + 1
		// Repeated marks and the quotes or brackets that close the sentence
		// belong to it.
		for end < len(rs) && strings.ContainsRune(".!?…”’\"')]）」。！？", rs[end]) {
			end++
		}
		if !cjk {
			if end >= len(rs) || rs[end] != ' ' {
				i = end - 1
				continue
			}
			next := end + 1
			if next >= len(rs) || !startsSentence(rs[next]) {
				i = end - 1
				continue
			}
			if r == '.' && end == i+1 && isAbbreviation(rs[start:i]) {
				continue
			}
		}
		if s := strings.TrimSpace(string(rs[start:end])); s != "" {
			out = append(out, s)
		}
		start = end
		i = end - 1
	}
	if s := strings.TrimSpace(string(rs[start:])); s != "" {
		out = append(out, s)
	}
	return out
}

// startsSentence reports whether r can begin a sentence.
func startsSentence(r rune) bool {
	return unicode.IsUpper(r) || unicode.IsDigit(r) || strings.ContainsRune("\"“‘'([（「", r) || unicode.Is(unicode.Han, r)
}

// isAbbreviation reports whether the word before a full stop is an
// abbreviation or an initial, so the stop does not end the sentence.
func isAbbreviation(before []rune) bool {
	j := len(before)
	for j > 0 && before[j-1] != ' ' && before[j-1] != '(' {
		j--
	}
	word := string(before[j:])
	if w := []rune(word); len(w) == 1 && unicode.IsUpper(w[0]) {
		return true // an initial, as in "J. Smith"
	}
	return abbreviations[strings.ToLower(word)]
}
