package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"transreader-go/internal/config"
)

// wordExample is one example sentence of a word.
type wordExample struct {
	EN string `json:"en"`
	ZH string `json:"zh"`
}

// wordSense is one meaning of a word, with the examples that show it.
type wordSense struct {
	Definition string        `json:"definition"`
	Examples   []wordExample `json:"examples"`
}

// wordMeaning groups the senses of a word under one part of speech.
type wordMeaning struct {
	Pos    string      `json:"pos"`
	ZH     string      `json:"zh"`
	Senses []wordSense `json:"senses"`
}

// wordResult is what the word popup shows.
type wordResult struct {
	Word     string        `json:"word"`
	Phonetic string        `json:"phonetic"`
	Audio    string        `json:"audio"`
	Meanings []wordMeaning `json:"meanings"`
	Examples []wordExample `json:"examples"`
	Synonyms []string      `json:"synonyms"`
	RelWords []string      `json:"rel_words"`
	Source   string        `json:"source"`
	Error    string        `json:"error,omitempty"`
}

// lookupWord asks Youdao's dictionary first, and the model when that has
// nothing, as the Python version did.
func lookupWord(ctx context.Context, cfg *config.Config, client *chatClient, word string) wordResult {
	if result, ok := youdaoLookup(ctx, cfg, word); ok {
		return result
	}
	return aiLookup(ctx, cfg, client, word)
}

func youdaoLookup(ctx context.Context, cfg *config.Config, word string) (wordResult, bool) {
	client, err := newChatClient(cfg)
	if err != nil {
		return wordResult{}, false
	}
	endpoint := "https://dict.youdao.com/jsonapi?q=" + url.QueryEscape(word)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return wordResult{}, false
	}
	resp, err := client.http.Do(req)
	if err != nil {
		return wordResult{Word: word}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return wordResult{}, false
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return wordResult{}, false
	}
	var data map[string]any
	if json.Unmarshal(body, &data) != nil {
		return wordResult{}, false
	}
	if result, ok := parseYoudao(word, data); ok {
		return result, true
	}
	return wordResult{}, false
}

// parseYoudao turns Youdao's JSON into what the popup shows: phonetics, the
// meanings grouped by part of speech, examples, synonyms and related words.
func parseYoudao(word string, data map[string]any) (wordResult, bool) {
	// The endpoint sometimes answers with another word's entry, and showing
	// "X is the 24th letter" under a word the reader asked about is worse than
	// showing nothing: only an entry that echoes the query is used.
	if echoed := strings.TrimSpace(asString(data["input"])); echoed != "" && !strings.EqualFold(echoed, word) {
		return wordResult{}, false
	}
	result := wordResult{Word: word, Source: "youdao"}

	// Phonetics.
	if simple := asMap(data["simple"]); simple != nil {
		if words := asSlice(simple["word"]); len(words) > 0 {
			first := asMap(words[0])
			us := asString(first["usphone"])
			uk := asString(first["ukphone"])
			switch {
			case us != "" && uk != "" && us != uk:
				result.Phonetic = fmt.Sprintf("US /%s/  UK /%s/", us, uk)
			case us != "":
				result.Phonetic = "/" + us + "/"
			case uk != "":
				result.Phonetic = "/" + uk + "/"
			}
		}
	}
	result.Audio = audioURLFor(word)

	// Chinese translations by part of speech. Each line of the ec section is
	// "n. 爆炸，爆破；冲击波" — the part of speech, then every sense under it.
	ec := asMap(data["ec"])
	ecWord := map[string]any(nil)
	if words := asSlice(ec["word"]); len(words) > 0 {
		ecWord = asMap(words[0])
	}
	zhByPos := map[string]string{}
	var ecPairs []struct{ pos, zh string }
	for _, raw := range asSlice(ecWord["trs"]) {
		for _, trRaw := range asSlice(asMap(raw)["tr"]) {
			line := asMap(asMap(trRaw)["l"])
			for _, iRaw := range asSlice(line["i"]) {
				pos, zh := splitPos(asString(iRaw))
				if pos == "" || zh == "" {
					continue
				}
				if _, seen := zhByPos[pos]; !seen {
					zhByPos[pos] = zh
					ecPairs = append(ecPairs, struct{ pos, zh string }{pos, zh})
				}
			}
		}
	}

	// Collins definitions with their examples.
	type collinsDef struct {
		pos        string
		definition string
		examples   []wordExample
	}
	var collinsDefs []collinsDef
	index := map[string]int{}
	if collins := asMap(data["collins"]); collins != nil {
		for _, rawEntry := range asSlice(collins["collins_entries"]) {
			entries := asMap(asMap(rawEntry)["entries"])
			for _, raw := range asSlice(entries["entry"]) {
				for _, teRaw := range asSlice(asMap(raw)["tran_entry"]) {
					te := asMap(teRaw)
					pos := asString(asMap(te["pos_entry"])["pos"])
					definition := asString(te["tran"])
					var examples []wordExample
					for _, sRaw := range asSlice(asMap(te["exam_sents"])["sent"]) {
						s := asMap(sRaw)
						en := asString(s["eng_sent"])
						if en != "" {
							examples = append(examples, wordExample{EN: en, ZH: asString(s["chn_sent"])})
						}
					}
					key := pos + "\x00" + definition
					if at, ok := index[key]; ok {
						collinsDefs[at].examples = append(collinsDefs[at].examples, examples...)
					} else {
						index[key] = len(collinsDefs)
						collinsDefs = append(collinsDefs, collinsDef{pos: pos, definition: definition, examples: examples})
					}
				}
			}
		}
	}

	if len(collinsDefs) > 0 {
		var order []string
		groups := map[string][]wordSense{}
		for _, cd := range collinsDefs {
			if _, ok := groups[cd.pos]; !ok {
				order = append(order, cd.pos)
			}
			groups[cd.pos] = append(groups[cd.pos], wordSense{Definition: cd.definition, Examples: cd.examples})
		}
		for _, pos := range order {
			result.Meanings = append(result.Meanings, wordMeaning{
				Pos: pos, ZH: zhForPos(pos, zhByPos), Senses: groups[pos],
			})
		}
	} else {
		for _, pair := range ecPairs {
			result.Meanings = append(result.Meanings, wordMeaning{Pos: pair.pos, ZH: pair.zh})
		}
	}

	// Bilingual examples.
	if blng := asMap(data["blng_sents_part"]); blng != nil {
		for _, raw := range asSlice(blng["sentence-pair"]) {
			if len(result.Examples) >= 3 {
				break
			}
			sp := asMap(raw)
			result.Examples = append(result.Examples, wordExample{
				EN: asString(sp["sentence"]), ZH: asString(sp["sentence-translation"]),
			})
		}
	}

	// Synonyms and related words.
	if syno := asMap(data["syno"]); syno != nil {
		for _, raw := range asSlice(syno["synos"]) {
			for _, w := range asSlice(asMap(raw)["ws"]) {
				if s := strings.TrimSpace(asString(w)); s != "" {
					result.Synonyms = append(result.Synonyms, s)
				}
			}
		}
	}
	if rel := asMap(data["rel_word"]); rel != nil {
		for _, raw := range asSlice(rel["rels"]) {
			for _, w := range asSlice(asMap(raw)["words"]) {
				if s := strings.TrimSpace(asString(asMap(w)["word"])); s != "" {
					result.RelWords = append(result.RelWords, s)
				}
			}
		}
	}
	result.Synonyms = firstN(result.Synonyms, 10)
	result.RelWords = firstN(result.RelWords, 10)

	if len(result.Meanings) == 0 && result.Phonetic == "" {
		return wordResult{}, false
	}
	return result, true
}

// splitPos splits "n. 爆炸，爆破" into the part of speech and the meanings.
// A line that does not start with one is not a translation.
func splitPos(s string) (string, string) {
	s = strings.TrimSpace(s)
	for _, p := range []string{"n.", "v.", "vt.", "vi.", "adj.", "adv.", "prep.", "conj.", "pron.", "num.", "art.", "int.", "abbr.", "aux.", "phr."} {
		if strings.HasPrefix(s, p) {
			return strings.TrimSuffix(p, "."), strings.TrimSpace(strings.TrimPrefix(s, p))
		}
	}
	return "", ""
}

// zhForPos finds the Chinese translation for a Collins part of speech, whose
// spelling differs from the dictionary's own.
func zhForPos(pos string, zhByPos map[string]string) string {
	short := pos
	for _, p := range []struct{ from, to string }{
		{"N-UNCOUNT", "n"}, {"N-COUNT", "n"}, {"N-VAR", "n"}, {"N-SING", "n"}, {"N-PLURAL", "n"},
		{"VERB", "v"}, {"ADJ", "adj"}, {"ADV", "adv"}, {"PREP", "prep"}, {"CONJ", "conj"}, {"PRON", "pron"},
	} {
		short = strings.ReplaceAll(short, p.from, p.to)
	}
	if short == "" {
		return ""
	}
	for key, zh := range zhByPos {
		if strings.HasPrefix(key, short[:1]) {
			return zh
		}
	}
	return ""
}

// aiLookup asks the model for the meanings, when the dictionary has none.
func aiLookup(ctx context.Context, cfg *config.Config, client *chatClient, word string) wordResult {
	result := wordResult{Word: word, Source: "ai"}
	if cfg.APIKey() == "" || client == nil {
		result.Error = "未配置 API Key，无法查词"
		return result
	}
	const prompt = `你是英汉词典。用户给你一个英文单词，返回它的词性、英文释义和中文释义。

## 输出
严格只输出 JSON 数组，不要 markdown 代码块，不要任何解释：
[{"pos":"n.","zh":"爆炸；冲击波","senses":[
  {"definition":"a big explosion, especially one caused by a bomb",
   "examples":[{"en":"250 people were killed in the blast.","zh":"250 人在这次爆炸中丧生。"}]}]}]

## 规则
1. pos 只用 n. / v. / adj. / adv. / prep. / conj. / pron. / phr. / abbr. 之一。
2. 按常用度最多 4 个义项，一个义项一条；zh 用中文，不超过 20 字，不写词性。
3. definition 是英文释义，一句话，不超过 20 词，用学习者能懂的词，不夹中文。
4. 每个义项最多 1 个例句，必须含该词；没有合适的就省略 examples 字段。
5. 输入是变形（-s / -ed / -ing / 比较级）时，按原形给义项。
6. 输入不是英文单词时，输出 []。`
	var out strings.Builder
	err := client.stream(ctx, cfg, prompt, word, 0, func(delta string) { out.WriteString(delta) })
	if err != nil {
		result.Error = "查词失败：" + err.Error()
		return result
	}
	content := strings.TrimSpace(out.String())
	if strings.HasPrefix(content, "```") {
		lines := strings.Split(content, "\n")
		if len(lines) >= 3 {
			content = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	var meanings []wordMeaning
	if err := json.Unmarshal([]byte(content), &meanings); err != nil {
		result.Error = "查词失败：返回的不是 JSON"
		return result
	}
	for _, meaning := range meanings {
		if meaning.Pos != "" || meaning.ZH != "" || len(meaning.Senses) > 0 {
			result.Meanings = append(result.Meanings, meaning)
		}
	}
	if len(result.Meanings) == 0 {
		result.Error = "词典里没有这个词的释义"
	}
	return result
}

// Helpers for the loosely typed Youdao JSON.

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func asString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return fmt.Sprintf("%v", t)
	}
	return ""
}

func firstN(items []string, n int) []string {
	if len(items) > n {
		return items[:n]
	}
	return items
}

var htmlTagRe = regexp.MustCompile(`(?i)</?(?:b|i|em|strong|span|br|sup|sub)\b[^>]*>`)

// plainText drops the HTML tags Youdao wraps words in, such as <b>presence</b>,
// while keeping its register notes, which read as angle brackets too: <正式>.
func plainText(s string) string {
	if !strings.Contains(s, "<") {
		return s
	}
	return strings.TrimSpace(htmlTagRe.ReplaceAllString(s, ""))
}
