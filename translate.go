package main

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"transreader-go/internal/apperr"
	"transreader-go/internal/config"
)

// Chunk is one piece of a sentence's grammar tree. A leaf has EN and ZH; a
// branch has Children and no EN/ZH of its own.
type Chunk struct {
	Role     string  `json:"role"`
	EN       string  `json:"en"`
	ZH       string  `json:"zh"`
	Children []Chunk `json:"children"`
}

// Explanation is a question the reader asked about a part of a sentence, and
// the answer it got. It stays with the sentence in the history.
type Explanation struct {
	Selected string `json:"selected"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
	At       string `json:"at"`
}

// Sentence is one translated sentence with its grammar analysis.
type Sentence struct {
	EN        string `json:"en"`
	ZH        string `json:"zh"`
	Structure string `json:"structure"`
	Tense     string `json:"tense"`
	Tip       string `json:"tip"`
	Analysis  struct {
		Chunks []Chunk `json:"chunks"`
	} `json:"analysis"`
	// Explanations are the questions asked about this sentence, which the
	// history keeps with it.
	Explanations []Explanation `json:"explanations,omitempty"`
}

// systemPromptFor picks the prompt for the display mode: the translation alone
// in 翻译, the translation with its grammar in 分析. A custom prompt from the
// config overrides both.
func systemPromptFor(c *config.Config) string {
	if c.SystemPrompt != nil && strings.TrimSpace(*c.SystemPrompt) != "" {
		return *c.SystemPrompt
	}
	if c.TranslateOnly() {
		return promptTranslate
	}
	return promptRead
}

// promptTranslate is the prompt of the 翻译 display mode: the translation of
// each sentence and nothing more, in the same JSON the reading prompt writes, so
// the parser and the window need nothing of their own.
const promptTranslate = "你是专业的英译中翻译，帮助中文母语技术学习者阅读英文。\n\n" +
	"## 任务\n将英文文本**逐句翻译**为中文。只翻译，不做任何语法分析。\n\n" +
	"## 输出格式\nJSON 数组，每句一个对象，只有 `en` 和 `zh` 两个字段，字段顺序 `en` → `zh`：\n```json\n[\n" +
	"  {\n    \"en\": \"The study shows that attention mechanisms, which were first proposed for translation, have become essential for most NLP tasks.\",\n" +
	"    \"zh\": \"该研究表明，注意力机制——最初为翻译提出——已成为大多数 NLP 任务的关键。\"\n  },\n" +
	"  {\n    \"en\": \"The encoder processes the input, while the decoder generates the output.\",\n" +
	"    \"zh\": \"编码器处理输入，而解码器生成输出。\"\n  }\n]\n```\n\n" +
	"## 规则\n" +
	"1. 按原文句子边界逐句翻译，不合并不拆分。`en` 照抄原文句子。\n" +
	"2. `zh`：自然流畅的中文意译。技术术语保留英文并括号注中文，如 \"attention mechanism（注意力机制）\"。\n" +
	"3. 不要输出 `structure`、`tense`、`analysis`、`tip` 或任何其他字段。\n" +
	"4. 只输出 JSON，不要输出任何其他内容，不要用 markdown 代码块包裹。\n"

// StreamUpdate is one step of a sentence streaming in. The model writes the
// JSON a piece at a time, so the window shows the sentence, then its tags, then
// the tree and the tip as they are written, as the web UI did.
type StreamUpdate struct {
	// Idx is the sentence this update belongs to, from 0.
	Idx int
	// Final is a sentence whose JSON closed: it replaces everything streamed.
	Final *Sentence
	// Revise marks an update to sentence Idx after it was finished: DeepL
	// translated it, and the model is adding its grammar.
	Revise bool

	// EN and ZH are the text written so far, before both are complete.
	EN, ZH string
	// HasEN and HasZH report which of them this update carries.
	HasEN, HasZH bool

	// Structure and Tense are the tags written so far.
	Structure, Tense string
	HasMeta          bool

	// Chunks are newly finished pieces of the tree, to append.
	Chunks []Chunk
	// PartialChunk is the piece being written; ChunkIdx says where it goes.
	PartialChunk *Chunk
	ChunkIdx     int

	// Tip is the grammar tip written so far.
	Tip     string
	TipDone bool
	HasTip  bool
}

// translateStream translates text, reporting every step as it arrives.
func translateStream(ctx context.Context, c *config.Config, client *chatClient, text string, onUpdate func(StreamUpdate)) error {
	return translateStreamWith(ctx, c, client, text, systemPromptFor(c), onUpdate)
}

// translateStreamWith is translateStream with a prompt of its own, which the
// writing assist uses: it replaces what the user is editing instead of adding
// to the reading list.
func translateStreamWith(ctx context.Context, c *config.Config, client *chatClient, text, systemPrompt string, onUpdate func(StreamUpdate)) error {
	p := &streamParser{sources: splitSourceSentences(text)}
	return client.stream(ctx, c, systemPrompt, text, 0.3, func(piece string) {
		p.feed(piece, onUpdate)
	})
}

// streamParser turns the model's JSON, written a piece at a time, into the
// updates the window draws.
type streamParser struct {
	sources []string
	buf     string

	idx            int
	chunksEmitted  int
	enStreamed     string
	zhStreamed     string
	structureSeen  string
	tenseSeen      string
	tipSeen        string
	partialChunk   string
	metaEmitted    bool
	partialEmitted bool
}

// feed adds a piece of the response and reports what changed.
func (p *streamParser) feed(piece string, emit func(StreamUpdate)) {
	p.buf += piece

	// A closed object is a finished sentence: it replaces all of the above.
	if objects, rest := extractObjects(p.buf); len(objects) > 0 {
		p.buf = rest
		for _, obj := range objects {
			var s Sentence
			if err := json.Unmarshal(obj, &s); err != nil {
				continue
			}
			if s.EN == "" && p.idx < len(p.sources) {
				s.EN = p.sources[p.idx]
			}
			if s.ZH == "" {
				s.ZH = s.EN
			}
			emit(StreamUpdate{Idx: p.idx, Final: &s})
			p.idx++
			p.nextSentence()
		}
		return
	}
	if strings.TrimSpace(p.buf) == "" {
		return
	}

	p.streamText(emit)
	p.partialSentence(emit)
	p.analysis(emit)
}

// nextSentence forgets what the last sentence streamed.
func (p *streamParser) nextSentence() {
	p.chunksEmitted = 0
	p.enStreamed, p.zhStreamed = "", ""
	p.structureSeen, p.tenseSeen, p.tipSeen = "", "", ""
	p.partialChunk = ""
	p.metaEmitted, p.partialEmitted = false, false
}

// streamText reports the en and zh as they are written, before both close.
func (p *streamParser) streamText(emit func(StreamUpdate)) {
	read := extractPartialString
	update := StreamUpdate{Idx: p.idx}
	if en, _ := read(p.buf, "en"); en != nil && *en != p.enStreamed {
		p.enStreamed = *en
		update.EN, update.HasEN = *en, true
	}
	if zh, _ := read(p.buf, "zh"); zh != nil && *zh != p.zhStreamed {
		p.zhStreamed = *zh
		update.ZH, update.HasZH = *zh, true
	}
	if update.HasEN || update.HasZH {
		emit(update)
	}
}

// partialSentence reports the sentence once both en and zh are complete.
func (p *streamParser) partialSentence(emit func(StreamUpdate)) {
	if p.partialEmitted {
		return
	}
	en, enDone := extractPartialString(p.buf, "en")
	zh, zhDone := extractPartialString(p.buf, "zh")
	if en == nil || zh == nil || !enDone || !zhDone {
		return
	}
	p.partialEmitted = true
	s := Sentence{EN: *en, ZH: *zh}
	emit(StreamUpdate{Idx: p.idx, Final: nil, EN: s.EN, ZH: s.ZH, HasEN: true, HasZH: true})
}

// analysis reports the tags, the tree pieces and the tip as they are written.
func (p *streamParser) analysis(emit func(StreamUpdate)) {
	update := StreamUpdate{Idx: p.idx}

	if !p.metaEmitted {
		s, sDone := extractPartialString(p.buf, "structure")
		t, tDone := extractPartialString(p.buf, "tense")
		if s != nil && *s != p.structureSeen {
			p.structureSeen = *s
			update.Structure, update.HasMeta = *s, true
		}
		if t != nil && *t != p.tenseSeen {
			p.tenseSeen = *t
			update.Tense, update.HasMeta = *t, true
		}
		if sDone && tDone {
			p.metaEmitted = true
		}
	}

	chunks, incomplete := extractChunks(p.buf, p.chunksEmitted)
	if len(chunks) > 0 {
		// The pieces start where the one being written stood: they take its
		// place, as the page replaced its streaming node.
		update.ChunkIdx = p.chunksEmitted
		update.Chunks = chunks
		p.chunksEmitted += len(chunks)
		p.partialChunk = ""
	} else if incomplete {
		if pc := extractPartialChunk(p.buf, p.chunksEmitted); pc != nil {
			key := partialChunkKey(pc)
			if key != p.partialChunk {
				p.partialChunk = key
				update.PartialChunk = pc
				update.ChunkIdx = p.chunksEmitted
			}
		}
	}

	if tip, done := extractPartialString(p.buf, "tip"); tip != nil && *tip != p.tipSeen {
		p.tipSeen = *tip
		update.Tip, update.HasTip, update.TipDone = *tip, true, done
	}

	if update.HasMeta || len(update.Chunks) > 0 || update.PartialChunk != nil || update.HasTip {
		emit(update)
	}
}

// splitSourceSentences splits the source text on ". " as the Python version
// does, to fill in an en the model left out.
func splitSourceSentences(text string) []string {
	var out []string
	for _, s := range strings.Split(strings.ReplaceAll(text, "\n", " "), ". ") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// extractObjects pulls the complete JSON objects out of a partially streamed
// array, returning them with the text left after the last one.
func extractObjects(text string) ([]json.RawMessage, string) {
	var objects []json.RawMessage
	i, n := 0, len(text)

	// Skip a Markdown code fence the model may have opened with.
	if trimmed := strings.TrimLeft(text, " \t\r\n"); strings.HasPrefix(trimmed, "```") {
		nl := strings.IndexByte(text, '\n')
		if nl < 0 {
			return objects, text
		}
		i = nl + 1
	}

	for i < n && strings.ContainsRune(" \t\n\r[,", rune(text[i])) {
		i++
	}

	for i < n {
		if strings.ContainsRune(" \t\n\r,]", rune(text[i])) {
			i++
			continue
		}
		if text[i] != '{' {
			i++
			continue
		}
		depth := 0
		inStr := false
		esc := false
		j := i
		closed := false
		for j < n {
			ch := text[j]
			if esc {
				esc = false
			} else if ch == '\\' && inStr {
				esc = true
			} else if ch == '"' {
				inStr = !inStr
			} else if !inStr {
				switch ch {
				case '{':
					depth++
				case '}':
					depth--
					if depth == 0 {
						frag := text[i : j+1]
						if json.Valid([]byte(frag)) {
							objects = append(objects, json.RawMessage(frag))
						}
						i = j + 1
						closed = true
					}
				}
			}
			if closed {
				break
			}
			j++
		}
		if !closed {
			break
		}
	}
	return objects, text[i:]
}

var partialENZHRe = regexp.MustCompile(`(?s)"en"\s*:\s*"((?:[^"\\]|\\.)*)"\s*,\s*"zh"\s*:\s*"((?:[^"\\]|\\.)*)"`)

// partialENZH reads the en and zh of the sentence being streamed, once both
// strings are complete.
func partialENZH(buf string) (string, string, bool) {
	m := partialENZHRe.FindStringSubmatch(buf)
	if m == nil {
		return "", "", false
	}
	return unescapeJSONString(m[1]), unescapeJSONString(m[2]), true
}

func unescapeJSONString(s string) string {
	var out string
	if json.Unmarshal([]byte(`"`+s+`"`), &out) == nil {
		return out
	}
	return s
}

// unmarshalSentence decodes one streamed sentence object.
func unmarshalSentence(raw string, s *Sentence) error {
	return json.Unmarshal([]byte(raw), s)
}

// translateText translates text without a window, collecting the sentences the
// stream parser finishes. With DeepL, an *analysisError comes back with the
// translated sentences when only the grammar analysis failed. It is what the CLI uses: the GUI shows the same
// updates as they arrive.
func translateText(ctx context.Context, cfg *config.Config, client *chatClient, text string) ([]Sentence, error) {
	var sentences []Sentence
	err := translate(ctx, cfg, client, text, func(u StreamUpdate) {
		switch {
		case u.Final == nil:
		case u.Revise && u.Idx < len(sentences):
			sentences[u.Idx] = *u.Final
		default:
			sentences = append(sentences, *u.Final)
		}
	})
	if err != nil {
		// An *analysisError comes with DeepL's sentences, which stand.
		return sentences, err
	}
	if len(sentences) == 0 {
		return nil, apperr.New("bad_model_output", "模型没有返回可解析的句子")
	}
	return sentences, nil
}
