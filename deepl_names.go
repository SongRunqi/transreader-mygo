package main

import (
	"regexp"
	"strings"
	"unicode"
)

// DeepL translates a product name as it would any word: "Claude" comes back
// as 克劳德. Names the reader should see as written are sent inside a tag
// DeepL leaves alone, and the tag is taken out of the translation again.

// keepTag is the tag DeepL is told to ignore.
const keepTag = "x"

var nameWordRe = regexp.MustCompile(`\p{L}[\p{L}\p{N}]*`)

// notNames are capitalised words that are not names to keep: DeepL should
// translate them as usual.
var notNames = map[string]bool{
	"I": true, "OK": true,
	"Monday": true, "Tuesday": true, "Wednesday": true, "Thursday": true, "Friday": true, "Saturday": true, "Sunday": true,
	"January": true, "February": true, "March": true, "April": true, "May": true, "June": true, "July": true,
	"August": true, "September": true, "October": true, "November": true, "December": true,
	"English": true, "Chinese": true, "Japanese": true, "Korean": true, "French": true, "German": true, "Spanish": true,
	"Italian": true, "Russian": true, "Portuguese": true, "Arabic": true, "American": true, "British": true, "European": true,
	"Asian": true, "African": true, "Internet": true, "Earth": true,
}

// isNameWord reports whether a word reads as a name: a capital inside it, as
// in GitHub or iPhone, or a capital first letter where no sentence starts.
// In a title-case heading every word starts with a capital, so there only a
// capital inside a word, or a word all in capitals like API, counts.
func isNameWord(w string, sentenceStart, titleCase bool) bool {
	rs := []rune(w)
	if len(rs) < 2 || notNames[w] {
		return false
	}
	for i := 1; i < len(rs); i++ {
		if unicode.IsUpper(rs[i]) && unicode.IsLower(rs[i-1]) {
			return true
		}
	}
	if titleCase {
		return strings.ToUpper(w) == w && strings.ToLower(w) != w
	}
	return !sentenceStart && unicode.IsUpper(rs[0])
}

// titleSmallWords are the words a title-case heading leaves in lower case.
var titleSmallWords = map[string]bool{
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true, "nor": true,
	"for": true, "so": true, "yet": true, "of": true, "in": true, "on": true, "at": true,
	"to": true, "by": true, "from": true, "with": true, "as": true, "into": true, "onto": true,
	"via": true, "vs": true, "over": true, "per": true, "up": true, "out": true, "off": true,
	"is": true, "are": true, "be": true, "your": true, "our": true, "its": true,
}

// isTitleCase reports whether s is written like a heading, as in "Large
// Language Models": at least two words, and every word but the small ones
// begins with a capital. A word after a hyphen may be either, as in
// "Step-by-step Guide", and so may a name like iPhone. A sentence has lower-case words besides those.
func isTitleCase(s string) bool {
	capital := 0
	for _, loc := range nameWordRe.FindAllStringIndex(s, -1) {
		w := s[loc[0]:loc[1]]
		if loc[0] > 0 && s[loc[0]-1] == '-' {
			continue
		}
		r := []rune(w)
		switch {
		case isNameWord(w, true, false):
			// A name like iPhone keeps its own casing.
		case unicode.IsUpper(r[0]):
			capital++
		case titleSmallWords[strings.ToLower(w)]:
		default:
			return false
		}
	}
	return capital >= 2
}

// startsAfter reports whether a word that follows text begins a sentence or
// a quotation, where a capital says nothing about names.
func startsAfter(text string) bool {
	t := strings.TrimRight(text, " \t\n")
	if t == "" {
		return true
	}
	r := []rune(t)
	return strings.ContainsRune(".!?:;\"“‘'(（「", r[len(r)-1])
}

// protectNames wraps the names in a sentence in the keep tag, escaping the
// rest for DeepL's XML handling. It reports whether it wrapped any.
func protectNames(s string) (string, bool) {
	var b strings.Builder
	last := 0
	open := false
	found := false
	title := isTitleCase(s)
	for _, loc := range nameWordRe.FindAllStringIndex(s, -1) {
		w := s[loc[0]:loc[1]]
		between := s[last:loc[0]]
		name := isNameWord(w, startsAfter(s[:loc[0]]), title)
		if open && (!name || strings.TrimSpace(between) != "" || strings.Count(between, " ") > 1) {
			b.WriteString("</" + keepTag + ">")
			open = false
		}
		b.WriteString(xmlEscape(between))
		if name && !open {
			b.WriteString("<" + keepTag + ">")
			open, found = true, true
		}
		b.WriteString(xmlEscape(w))
		last = loc[1]
	}
	if open {
		b.WriteString("</" + keepTag + ">")
	}
	b.WriteString(xmlEscape(s[last:]))
	return b.String(), found
}

// unprotectNames takes the keep tags and the escaping out of a translation.
func unprotectNames(s string) string {
	s = strings.NewReplacer("<"+keepTag+">", "", "</"+keepTag+">", "").Replace(s)
	return strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", "\"", "&apos;", "'", "&amp;", "&").Replace(s)
}

func xmlEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}
