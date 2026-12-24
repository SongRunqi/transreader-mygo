package main

import (
	"context"
	"strings"
	"testing"
)

func TestProtectNames(t *testing.T) {
	for in, want := range map[string]string{
		"Get done ahead of Claude.":      "Get done ahead of <x>Claude</x>.",
		"Install Claude Code with npm.":  "Install <x>Claude Code</x> with npm.",
		"GitHub Actions runs the tests.": "<x>GitHub Actions</x> runs the tests.",
		"Buy an iPhone on Monday.":       "Buy an <x>iPhone</x> on Monday.",
		"I wrote it in English.":         "I wrote it in English.",
		// A title-case heading is not a row of names.
		"Recursive Self-Improvement":                "Recursive Self-Improvement",
		"Large Language Models":                     "Large Language Models",
		"The Art of War":                            "The Art of War",
		"Using GitHub Actions":                      "Using <x>GitHub</x> Actions",
		"REST API Design":                           "<x>REST API</x> Design",
		"Getting Started with iPhone":               "Getting Started with <x>iPhone</x>",
		"He said \"Hello there.\" & left <quickly>": "He said \"Hello there.\" &amp; left &lt;quickly&gt;",
	} {
		got, _ := protectNames(in)
		if got != want {
			t.Errorf("protectNames(%q)\n got %q\nwant %q", in, got, want)
		}
		if back := unprotectNames(got); back != in {
			t.Errorf("unprotectNames gives %q, want %q", back, in)
		}
	}
}

func TestIsTitleCase(t *testing.T) {
	for s, want := range map[string]bool{
		"Recursive Self-Improvement":    true,
		"The Art of War":                true,
		"Step-by-step Guide":            true,
		"Getting started":               false,
		"Install Claude Code with npm.": false,
		"Get done ahead of Claude.":     false,
		"Claude":                        false,
	} {
		if got := isTitleCase(s); got != want {
			t.Errorf("isTitleCase(%q) = %v, want %v", s, got, want)
		}
	}
}

// TestDeepLKeepsNames checks the request DeepL gets: the names in a tag it
// ignores, as XML, and the tags gone from the translation.
func TestDeepLKeepsNames(t *testing.T) {
	f := newFakeDeepL(t, map[string]int64{"a:fx": 1000})
	got, err := testClient(t).deeplTranslate(context.Background(), []string{"a:fx"}, []string{"Get done ahead of Claude.", "Fine & dandy."}, "")
	if err != nil {
		t.Fatal(err)
	}
	if f.request.TagHandling != "xml" || len(f.request.IgnoreTags) != 1 || f.request.IgnoreTags[0] != "x" {
		t.Errorf("request %+v", f.request)
	}
	if f.request.Text[0] != "Get done ahead of <x>Claude</x>." || f.request.Text[1] != "Fine &amp; dandy." {
		t.Errorf("texts sent %q", f.request.Text)
	}
	for _, s := range got {
		if strings.Contains(s, "<x>") || strings.Contains(s, "&amp;") {
			t.Errorf("translation kept markup: %q", s)
		}
	}
}

// TestDeepLWithoutNamesSendsPlainText leaves a request with no names as it
// always was.
func TestDeepLWithoutNamesSendsPlainText(t *testing.T) {
	f := newFakeDeepL(t, map[string]int64{"a:fx": 1000})
	if _, err := testClient(t).deeplTranslate(context.Background(), []string{"a:fx"}, []string{"Cats & dogs sleep."}, ""); err != nil {
		t.Fatal(err)
	}
	if f.request.TagHandling != "" || f.request.Text[0] != "Cats & dogs sleep." {
		t.Errorf("request %+v", f.request)
	}
}
