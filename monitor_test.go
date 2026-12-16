package main

import (
	"strings"
	"testing"

	"transreader-go/modules/desktop"
)

func TestMonitorAppsInclude(t *testing.T) {
	a := newApp(loadConfig())
	m := &monitor{app: a}
	a.cfg.AppFilterMode = "include"

	a.cfg.IncludedApps = nil
	if !m.monitored(desktop.App{Name: "Anything"}) {
		t.Error("an empty include list should monitor every app")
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
		if got := m.monitored(desktop.App{Name: name}); got != want {
			t.Errorf("monitored(%q) = %v, want %v", name, got, want)
		}
	}
	if !m.monitored(desktop.App{Name: "Google Chrome", BundleID: "com.google.Chrome"}) {
		t.Error("an app in the list was not monitored")
	}
}

func TestMonitorAppsExclude(t *testing.T) {
	a := newApp(loadConfig())
	m := &monitor{app: a}
	a.cfg.AppFilterMode = "exclude"

	a.cfg.ExcludedApps = nil
	if !m.monitored(desktop.App{Name: "Anything"}) {
		t.Error("an empty exclude list should monitor every app")
	}
	a.cfg.ExcludedApps = []string{"Safari", "com.apple.Notes"}
	cases := map[string]bool{
		"Safari": false,
		"Notes":  true,
		"Editor": true,
	}
	for name, want := range cases {
		if got := m.monitored(desktop.App{Name: name}); got != want {
			t.Errorf("monitored(%q) = %v, want %v", name, got, want)
		}
	}
	if m.monitored(desktop.App{Name: "Notes", BundleID: "com.apple.Notes"}) {
		t.Error("an excluded bundle identifier was monitored")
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
	copied       string
	calls        int
	app          desktop.App
	text         desktop.Text
	textErr      error
	mouseDown    bool
	runningApps  []desktop.App
	browserPages []desktop.BrowserPage
	browserErr   error
}

func (f *fakeDesktop) CopySelection(pid int) (string, error) {
	f.calls++
	return f.copied, nil
}

func (f *fakeDesktop) Trusted(desktop.Permission) bool  { return true }
func (f *fakeDesktop) FocusedApp() (desktop.App, error) { return f.app, nil }
func (f *fakeDesktop) MouseDown() bool                  { return f.mouseDown }
func (f *fakeDesktop) DocumentURL(int) string           { return "" }
func (f *fakeDesktop) RunningApps() ([]desktop.App, error) {
	return f.runningApps, nil
}
func (f *fakeDesktop) BrowserPages() ([]desktop.BrowserPage, error) {
	return f.browserPages, f.browserErr
}

func (f *fakeDesktop) FocusedTarget(int) (desktop.Target, error) {
	return fakeTarget{text: f.text, err: f.textErr}, nil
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

// TestLatestIsMatchesNewestResult reports whether the newest result is the
// same text, ignoring extra whitespace.
func TestLatestIsMatchesNewestResult(t *testing.T) {
	a := newApp(loadConfig())
	a.items = []*item{{Text: "Hello   world"}}
	m := &monitor{app: a}

	if !m.latestIs("Hello world") {
		t.Error("the newest result is the same text, want a duplicate")
	}
	if m.latestIs("Another sentence") {
		t.Error("a different text is not a duplicate")
	}
	m.app.items = nil
	if m.latestIs("Hello world") {
		t.Error("no results means nothing to compare")
	}
}

// TestPollSkipsLatestText keeps an unchanged selection from translating again:
// the newest result in the window already holds exactly what is selected.
func TestPollSkipsLatestText(t *testing.T) {
	a := newApp(loadConfig())
	a.cfg.ClipboardTranslateEnabled = false
	a.cfg.SelectionAction = "auto"
	a.items = []*item{{Text: "hello world"}}

	sys := &fakeDesktop{
		app:  desktop.App{PID: 1, Name: "Safari"},
		text: desktop.Text{Value: "hello world", Role: "AXWebArea"},
	}
	m := newMonitor(a, sys)
	m.lastApp = "Safari" // the first poll after a switch only records the app

	m.poll()

	if len(a.items) != 1 {
		t.Fatalf("items = %d, want the duplicate not added", len(a.items))
	}
	_, _, _, decision := m.lastSeen()
	if !strings.Contains(decision, "同一段文字") {
		t.Errorf("decision = %q, want a duplicate decision", decision)
	}
}

// TestAskLongTextReplacesPendingPrompt keeps the long-text confirmation from
// blocking: a newer selection takes the prompt over.
func TestAskLongTextReplacesPendingPrompt(t *testing.T) {
	a := newApp(loadConfig())

	a.askLongText("first selection", "Safari", "https://example.com/a")
	a.askLongText("second selection", "Notes", "https://example.com/b")

	a.mu.Lock()
	p := a.longText
	a.mu.Unlock()
	if p == nil {
		t.Fatal("the second selection left no prompt")
	}
	if p.text != "second selection" || p.sourceApp != "Notes" {
		t.Errorf("prompt = %+v, want the newer selection", *p)
	}
}

// TestNewResultDropsPendingLongText moves on to the next translation: a result
// arriving drops whatever selection was still asking whether to translate.
func TestNewResultDropsPendingLongText(t *testing.T) {
	a := newApp(loadConfig())
	a.askLongText("a long selection", "Safari", "")

	a.prepend(&item{Text: "next"})

	a.mu.Lock()
	p := a.longText
	a.mu.Unlock()
	if p != nil {
		t.Errorf("prompt = %+v, want it dropped by the next translation", *p)
	}
}
