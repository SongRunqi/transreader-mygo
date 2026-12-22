package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
)

// promptExample is the JSON a prompt shows the model as its example output.
func promptExample(t *testing.T, prompt string) []Sentence {
	t.Helper()
	start := strings.Index(prompt, "```json\n")
	end := strings.Index(prompt[start+1:], "\n```")
	if start < 0 || end < 0 {
		t.Fatal("prompt has no ```json example")
	}
	var out []Sentence
	if err := json.Unmarshal([]byte(prompt[start+len("```json\n"):start+1+end]), &out); err != nil {
		t.Fatalf("example does not parse: %v", err)
	}
	return out
}

// TestPromptExamplesCoverTheirSentence checks that the analysis prompts'
// examples parse as the window reads them and that their leaves, in order,
// spell the sentence's words: what rule 3 asks of the model, contractions
// included.
func TestPromptExamplesCoverTheirSentence(t *testing.T) {
	for name, prompt := range map[string]string{"read": promptRead, "deepl": promptGrammarDeepL} {
		ex := promptExample(t, prompt)
		var sawLet bool
		for _, s := range ex {
			var leaves []string
			for _, ch := range s.Analysis.Chunks {
				collectLeaves(ch, &leaves)
			}
			// The examples leave some commas and full stops out of the
			// leaves, so only the words and their apostrophes count.
			squash := func(x string) string {
				return strings.Map(func(r rune) rune {
					if r == '\'' || unicode.IsLetter(r) || unicode.IsDigit(r) {
						return r
					}
					return -1
				}, x)
			}
			if got, want := squash(strings.Join(leaves, "")), squash(s.EN); got != want {
				t.Errorf("%s: leaves of %q spell %q", name, s.EN, got)
			}
			if strings.HasPrefix(s.EN, "Let's") {
				sawLet = true
				if s.Tense != "无（祈使句）" {
					t.Errorf("%s: imperative example has tense %q", name, s.Tense)
				}
			}
		}
		if !sawLet {
			t.Errorf("%s: no let-imperative example", name)
		}
	}
}

// TestAnalysisPromptsShareTheMethod checks that both prompts 分析 can use
// teach the same way to analyse, and the same tree.
func TestAnalysisPromptsShareTheMethod(t *testing.T) {
	for name, prompt := range map[string]string{"read": promptRead, "deepl": promptGrammarDeepL} {
		for _, part := range []string{analysisMethod, analysisTreeRule, analysisSplitRules} {
			if !strings.Contains(prompt, part) {
				t.Errorf("%s prompt lacks %.40q", name, part)
			}
		}
	}
}
