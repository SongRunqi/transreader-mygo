package main

import (
	"regexp"
	"sort"
	"strings"
)

// grammarTag is one point of the fixed taxonomy the history digest counts and
// the skill's quizzes name. A key is stable across versions; the label is what
// the reader sees.
type grammarTag struct {
	Key      string
	Label    string
	Category string
	// Keywords are matched against the structure, tense, tip and chunk roles
	// the model writes. They are Chinese because the prompts answer in Chinese.
	Keywords []string
}

// grammarTags is the taxonomy. Order is the order a report lists unrelated
// tags in; matching does not depend on it because the keys are deduplicated.
var grammarTags = []grammarTag{
	// Clauses.
	{Key: "clause_relative", Label: "定语从句", Category: "clause",
		Keywords: []string{"定语从句", "关系代词", "关系副词", "非限制性定语"}},
	{Key: "clause_adverbial", Label: "状语从句", Category: "clause",
		Keywords: []string{"状语从句"}},
	{Key: "clause_nominal_object", Label: "宾语从句", Category: "clause",
		Keywords: []string{"宾语从句"}},
	{Key: "clause_nominal_subject", Label: "主语从句", Category: "clause",
		Keywords: []string{"主语从句"}},
	{Key: "clause_nominal_predicative", Label: "表语从句", Category: "clause",
		Keywords: []string{"表语从句"}},
	{Key: "clause_nominal_appositive", Label: "同位语从句", Category: "clause",
		Keywords: []string{"同位语从句"}},

	// Non-finite forms.
	{Key: "nonfinite_infinitive", Label: "不定式", Category: "nonfinite",
		Keywords: []string{"不定式"}},
	{Key: "nonfinite_gerund", Label: "动名词", Category: "nonfinite",
		Keywords: []string{"动名词"}},
	{Key: "nonfinite_participle", Label: "分词", Category: "nonfinite",
		Keywords: []string{"现在分词", "过去分词", "分词短语", "分词作"}},
	{Key: "absolute_construction", Label: "独立主格", Category: "nonfinite",
		Keywords: []string{"独立主格"}},

	// Tense and voice.
	{Key: "tense_simple_present", Label: "一般现在时", Category: "tense",
		Keywords: []string{"一般现在时"}},
	{Key: "tense_simple_past", Label: "一般过去时", Category: "tense",
		Keywords: []string{"一般过去时"}},
	{Key: "tense_future", Label: "一般将来时", Category: "tense",
		Keywords: []string{"一般将来时", "将来时"}},
	{Key: "tense_present_perfect", Label: "现在完成时", Category: "tense",
		Keywords: []string{"现在完成时"}},
	{Key: "tense_past_perfect", Label: "过去完成时", Category: "tense",
		Keywords: []string{"过去完成时"}},
	{Key: "tense_future_perfect", Label: "将来完成时", Category: "tense",
		Keywords: []string{"将来完成时"}},
	{Key: "tense_progressive", Label: "进行时", Category: "tense",
		Keywords: []string{"现在进行时", "过去进行时", "进行时"}},
	{Key: "passive_voice", Label: "被动语态", Category: "voice",
		Keywords: []string{"被动语态", "被动句", "被动"}},

	// Sentence-level points.
	{Key: "subject_verb_agreement", Label: "主谓一致", Category: "usage",
		Keywords: []string{"主谓一致"}},
	{Key: "articles", Label: "冠词", Category: "usage",
		Keywords: []string{"冠词"}},
	{Key: "prepositions", Label: "介词搭配", Category: "usage",
		Keywords: []string{"介词", "固定搭配"}},
	{Key: "modal_verbs", Label: "情态动词", Category: "usage",
		Keywords: []string{"情态动词"}},
	{Key: "subjunctive", Label: "虚拟语气", Category: "usage",
		Keywords: []string{"虚拟语气"}},
	{Key: "inversion", Label: "倒装", Category: "sentence",
		Keywords: []string{"倒装"}},
	{Key: "emphasis", Label: "强调句", Category: "sentence",
		Keywords: []string{"强调句"}},
	{Key: "comparison", Label: "比较结构", Category: "sentence",
		Keywords: []string{"比较级", "比较结构", "as...as"}},
	{Key: "parallelism", Label: "平行结构", Category: "sentence",
		Keywords: []string{"平行结构", "并列结构"}},
	{Key: "word_order", Label: "语序", Category: "sentence",
		Keywords: []string{"语序", "词序"}},
	{Key: "conjunctions", Label: "连词", Category: "usage",
		Keywords: []string{"连词"}},
	{Key: "pronouns", Label: "代词指代", Category: "usage",
		Keywords: []string{"代词", "指代"}},
}

var tagByKey = func() map[string]grammarTag {
	m := make(map[string]grammarTag, len(grammarTags))
	for _, t := range grammarTags {
		m[t.Key] = t
	}
	return m
}()

// relativeClauseRe and the others read English the model quoted in a tip, for
// the cases where it named no Chinese structure.
var (
	relativeClauseRe = regexp.MustCompile(`(?i)\b(which|who|whom|whose)\b`)
	passiveBeRe      = regexp.MustCompile(`(?i)\b(is|are|was|were|be|been|being)\s+\w+(ed|en)\b`)
	perfectRe        = regexp.MustCompile(`(?i)\b(have|has|had)\s+\w+(ed|en)\b`)
	modalRe          = regexp.MustCompile(`(?i)\b(can|could|may|might|must|should|would)\b`)
)

// sentenceTagKeys returns the taxonomy keys one translated sentence touches:
// its structure, tense, tip, every chunk role, and a few English patterns.
func sentenceTagKeys(s Sentence) []string {
	var b strings.Builder
	b.WriteString(s.Structure)
	b.WriteString(" ")
	b.WriteString(s.Tense)
	b.WriteString(" ")
	b.WriteString(s.Tip)
	walkChunks(s.Analysis.Chunks, func(ch Chunk) {
		b.WriteString(" ")
		b.WriteString(ch.Role)
	})
	text := b.String()
	keys := tagKeysInText(text)
	if relativeClauseRe.MatchString(s.EN) && !containsKey(keys, "clause_relative") {
		keys = append(keys, "clause_relative")
	}
	if passiveBeRe.MatchString(s.EN) && !containsKey(keys, "passive_voice") {
		keys = append(keys, "passive_voice")
	}
	if perfectRe.MatchString(s.EN) && !containsKey(keys, "tense_present_perfect") {
		keys = append(keys, "tense_present_perfect")
	}
	if modalRe.MatchString(s.EN) && !containsKey(keys, "modal_verbs") {
		keys = append(keys, "modal_verbs")
	}
	sort.Strings(keys)
	return keys
}

func walkChunks(chunks []Chunk, fn func(Chunk)) {
	for _, ch := range chunks {
		fn(ch)
		walkChunks(ch.Children, fn)
	}
}

// tagKeysInText finds the taxonomy keys whose keywords appear in text.
func tagKeysInText(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	lower := strings.ToLower(text)
	var keys []string
	for _, t := range grammarTags {
		for _, kw := range t.Keywords {
			if strings.Contains(lower, strings.ToLower(kw)) {
				keys = append(keys, t.Key)
				break
			}
		}
	}
	return keys
}

// tagForName accepts a key or its Chinese label, so a skill may write either.
func tagForName(name string) (grammarTag, bool) {
	name = strings.TrimSpace(name)
	if t, ok := tagByKey[name]; ok {
		return t, true
	}
	for _, t := range grammarTags {
		if t.Label == name {
			return t, true
		}
	}
	return grammarTag{}, false
}

func tagLabel(key string) string {
	if t, ok := tagByKey[key]; ok {
		return t.Label
	}
	return key
}

// tagKeysInFreeText adds the English patterns to the keyword match, for
// selections, questions and writing corrections that quote no Chinese label.
func tagKeysInFreeText(text string) []string {
	keys := tagKeysInText(text)
	if relativeClauseRe.MatchString(text) && !containsKey(keys, "clause_relative") {
		keys = append(keys, "clause_relative")
	}
	if passiveBeRe.MatchString(text) && !containsKey(keys, "passive_voice") {
		keys = append(keys, "passive_voice")
	}
	if perfectRe.MatchString(text) && !containsKey(keys, "tense_present_perfect") {
		keys = append(keys, "tense_present_perfect")
	}
	if modalRe.MatchString(text) && !containsKey(keys, "modal_verbs") {
		keys = append(keys, "modal_verbs")
	}
	return keys
}

// writingNoteTagKey maps one grammar fix to a taxonomy key, looking at the
// type the model wrote and the changed text.
func writingNoteTagKey(n writingNote) string {
	text := strings.Join([]string{n.Type, n.From, n.To, n.Reason}, " ")
	keys := tagKeysInFreeText(text)
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

func containsKey(keys []string, key string) bool {
	for _, k := range keys {
		if k == key {
			return true
		}
	}
	return false
}

// taxonomyVersion changes when the list above changes, so a digest can say
// which one it counted with.
const taxonomyVersion = 1
