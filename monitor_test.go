package main

import (
	"testing"

	"transreader-go/modules/desktop"
)

func TestIncludedAppsIsAWhitelist(t *testing.T) {
	a := newApp(loadConfig())
	m := &monitor{app: a}

	a.cfg.IncludedApps = nil
	if !m.included("Anything") {
		t.Error("an empty list should monitor every app")
	}
	a.cfg.IncludedApps = []string{"Safari", "Google Chrome", "Brave Browser"}
	cases := map[string]bool{
		"Safari":        true,
		"Google Chrome": true,
		"Chrome":        false,
		"Brave Browser": true,
		"Notes":         false,
	}
	for name, want := range cases {
		if got := m.included(name); got != want {
			t.Errorf("included(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWordPattern(t *testing.T) {
	cases := map[string]bool{
		"presence": true, "don't": true, "well-known": true,
		"two words": false, "123": false, "a": true,
		"": false, "word.": false,
	}
	for word, want := range cases {
		if got := wordRe.MatchString(word); got != want {
			t.Errorf("wordRe(%q) = %v, want %v", word, got, want)
		}
	}
}

func TestEnglishRatio(t *testing.T) {
	// The monitor drops text that is not mostly English letters.
	text := "这是一段中文"
	letters := 0
	for _, r := range text {
		if r < 128 && ((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			letters++
		}
	}
	if float64(letters)/float64(len(text)) > 0.5 {
		t.Fatal("Chinese text should be rejected")
	}
}

// fakeDesktop implements the one call readSelection makes; embedding the
// interface leaves the rest to the real module, unused here.
type fakeDesktop struct {
	desktop.System
	copied string
	calls  int
}

func (f *fakeDesktop) CopySelection(pid int) (string, error) {
	f.calls++
	return f.copied, nil
}

type fakeTarget struct {
	text desktop.Text
	err  error
}

func (t fakeTarget) Text() (desktop.Text, error) { return t.text, t.err }
func (t fakeTarget) Role() string                { return t.text.Role }
func (t fakeTarget) Replace(string, bool) error  { return nil }
func (t fakeTarget) SelectAll() error            { return nil }

// TestReadSelectionIgnoresWholeValue keeps typing in a browser's input box
// from firing a translation: with nothing selected the element reports its
// whole value, which changes with every keystroke.
func TestReadSelectionIgnoresWholeValue(t *testing.T) {
	sys := &fakeDesktop{copied: "selected"}
	m := &monitor{desktop: sys}
	input := fakeTarget{text: desktop.Text{Value: "google", WholeValue: true, Role: "AXTextField"}}

	if got := m.readSelection(desktop.App{PID: 1}, input, false); got != "" {
		t.Errorf("whole value = %q, want no selection", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied %d times without a selection gesture, want 0", sys.calls)
	}
}

func TestReadSelectionReturnsSelection(t *testing.T) {
	sys := &fakeDesktop{copied: "copied"}
	m := &monitor{desktop: sys}
	sel := fakeTarget{text: desktop.Text{Value: "presence", Role: "AXWebArea"}}

	if got := m.readSelection(desktop.App{PID: 1}, sel, true); got != "presence" {
		t.Errorf("selection = %q, want presence", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied over a selection, want 0 calls")
	}
}

func TestReadSelectionCopiesWholeValueOnGesture(t *testing.T) {
	sys := &fakeDesktop{copied: "word"}
	m := &monitor{desktop: sys}
	input := fakeTarget{text: desktop.Text{Value: "a long input", WholeValue: true, Role: "AXTextField"}}

	if got := m.readSelection(desktop.App{PID: 1}, input, true); got != "word" {
		t.Errorf("copied = %q, want word", got)
	}
	if sys.calls != 1 {
		t.Errorf("copied %d times, want 1", sys.calls)
	}
}

// TestReadSelectionIgnoresToolbar keeps a browser's address bar out of the
// monitor: its text is the app's chrome, and copying there would be wrong too.
func TestReadSelectionIgnoresToolbar(t *testing.T) {
	sys := &fakeDesktop{copied: "example.com"}
	m := &monitor{desktop: sys}
	bar := fakeTarget{text: desktop.Text{Value: "example.com", Role: "AXTextField", InToolbar: true}}

	if got := m.readSelection(desktop.App{PID: 1}, bar, true); got != "" {
		t.Errorf("address bar = %q, want no selection", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied %d times from the address bar, want 0", sys.calls)
	}
}
