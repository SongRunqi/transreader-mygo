package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"transreader-go/internal/config"
	"transreader-go/modules/desktop"
)

func TestMonitorAppsInclude(t *testing.T) {
	a := newApp(config.Load())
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
	a := newApp(config.Load())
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
	screenshot   bool
	copyErr      error
	runningApps  []desktop.App
	browserPages []desktop.BrowserPage
	browserErr   error
	// onCopy runs as the copy happens, to see what surrounds it.
	onCopy func()
}

func (f *fakeDesktop) CopySelection(pid int) (string, error) {
	f.calls++
	if f.onCopy != nil {
		f.onCopy()
	}
	if f.copyErr != nil {
		return "", f.copyErr
	}
	return f.copied, nil
}

func (f *fakeDesktop) Trusted(desktop.Permission) bool  { return true }
func (f *fakeDesktop) FocusedApp() (desktop.App, error) { return f.app, nil }
func (f *fakeDesktop) MouseDown() bool                  { return f.mouseDown }
func (f *fakeDesktop) ScreenshotActive() bool           { return f.screenshot }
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

func TestReadSelectionReturnsSelection(t *testing.T) {
	sys := &fakeDesktop{copied: "copied"}
	m := &monitor{desktop: sys}
	sel := fakeTarget{text: desktop.Text{Value: "presence", Role: "AXWebArea"}}

	if got := m.readSelection(sel); got != "presence" {
		t.Errorf("selection = %q, want presence", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied over a selection, want 0 calls")
	}
}

// TestReadSelectionNeverCopies reads nothing, and presses no Cmd+C, when the
// element reports its whole value rather than a selection, as web views and
// Electron apps do: a copy would be an entry in every clipboard history app.
func TestReadSelectionNeverCopies(t *testing.T) {
	sys := &fakeDesktop{copied: "word"}
	m := &monitor{desktop: sys}
	input := fakeTarget{text: desktop.Text{Value: "a long input", WholeValue: true, Role: "AXTextField"}}

	if got := m.readSelection(input); got != "" {
		t.Errorf("selection = %q, want none", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied %d times, want 0", sys.calls)
	}
}

// TestReadSelectionIgnoresToolbar keeps a browser's address bar out of the
// monitor: its text is the app's chrome.
func TestReadSelectionIgnoresToolbar(t *testing.T) {
	sys := &fakeDesktop{copied: "example.com"}
	m := &monitor{desktop: sys}
	bar := fakeTarget{text: desktop.Text{Value: "example.com", Role: "AXTextField", InToolbar: true}}

	if got := m.readSelection(bar); got != "" {
		t.Errorf("address bar = %q, want no selection", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied %d times from the address bar, want 0", sys.calls)
	}
}

// TestScreenshotDragIsNoSelection keeps the drag that draws a screenshot's
// region from being read as a selection: the screenshot is on its way to the
// clipboard, and a Cmd+C then would race it.
func TestScreenshotDragIsNoSelection(t *testing.T) {
	sys := &fakeDesktop{screenshot: true}
	m := &monitor{desktop: sys, pointer: func() (mygo.Point, bool) { return mygo.Point{}, true }}
	start := time.Now()
	m.watchMouse(true, start, true)
	m.pointer = func() (mygo.Point, bool) { return mygo.Point{X: 200, Y: 120}, true }
	if _, ok := m.watchMouse(false, start.Add(400*time.Millisecond), true); ok {
		t.Error("a drag with the screenshot tool showing counted as a selection")
	}

	sys.screenshot = false
	m.watchMouse(true, start.Add(time.Second), true)
	if _, ok := m.watchMouse(false, start.Add(1400*time.Millisecond), true); !ok {
		t.Error("an ordinary drag did not count as a selection")
	}
}

// cardProviderOnce registers, once for the whole test run, a provider that
// answers every request with an error at once: translations the card starts
// end in the background after a test returns, and must find it still there.
var cardProviderOnce sync.Once

// testProvider points the app at that provider, for tests that open the card
// without a network.
func testProvider(t *testing.T, a *app) {
	t.Helper()
	cardProviderOnce.Do(func() {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "no", http.StatusBadRequest)
		}))
		config.Providers["test-card"] = config.Provider{Name: "Test", BaseURL: srv.URL, Model: "m"}
	})
	a.cfg.Provider = "test-card"
	a.cfg.APIKeys = map[string]string{"test-card": "k"}
	client, err := newChatClient(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.client = client
}

// selectingMonitor is a running monitor over a fake app with text selected.
func selectingMonitor(t *testing.T, action, text string) (*app, *monitor) {
	t.Helper()
	a := newApp(config.Load())
	testProvider(t, a)
	a.cfg.SelectionAction = action
	a.cfg.AppFilterMode = "include"
	a.cfg.IncludedApps = nil
	a.cfg.ExcludedURLs = nil
	sys := &fakeDesktop{
		app:  desktop.App{PID: 7, Name: "Safari"},
		text: desktop.Text{Value: text, Role: "AXWebArea"},
	}
	m := newMonitor(a, sys)
	m.running = true
	a.monitor = m
	return a, m
}

// TestCardModeAnswersInPlace opens the result card for a selection when the
// settings say to answer at once: the main window stays where it is.
func TestCardModeAnswersInPlace(t *testing.T) {
	a, m := selectingMonitor(t, "auto", "The study shows that attention works.")

	m.handle(selectionGesture{at: mygo.Point{X: 300, Y: 200}, known: true})

	card := a.currentCard()
	if card == nil || card.Word || card.Sel.Text != "The study shows that attention works." || card.Sel.PID != 7 {
		t.Fatalf("card = %+v", card)
	}
	if a.currentBar() != nil {
		t.Error("the bar showed in card mode")
	}
	if !card.Item.inCard || card.Item.Source != "selection" {
		t.Errorf("item inCard=%v source=%q", card.Item.inCard, card.Item.Source)
	}
	if _, _, _, d := m.lastSeen(); d != "已出结果卡" {
		t.Errorf("decision = %q", d)
	}
}

// TestCardModeLongTextShowsTheBar asks before translating a long selection:
// the bar shows, and its 翻译 is the yes.
func TestCardModeLongTextShowsTheBar(t *testing.T) {
	long := strings.Repeat("The study shows that attention works. ", 20)
	a, m := selectingMonitor(t, "auto", long)
	a.cfg.LongTextThreshold = 500

	m.handle(selectionGesture{})

	if a.currentCard() != nil {
		t.Error("a long selection opened the card without asking")
	}
	if a.currentBar() == nil {
		t.Error("a long selection showed no bar")
	}
}

// TestSameTextAgainIsANewAsk brings the bar back for the same text selected
// again: every gesture is a new ask.
func TestSameTextAgainIsANewAsk(t *testing.T) {
	a, m := selectingMonitor(t, "bar", "attention works")
	m.handle(selectionGesture{})
	if a.currentBar() == nil {
		t.Fatal("no bar")
	}
	a.hideFloatBar()
	m.handle(selectionGesture{})
	if a.currentBar() == nil {
		t.Fatal("selecting the same text again brought no bar")
	}
}

// TestOwnWindowIsNotRead leaves a selection in the app's own windows alone:
// the main window and the card pick words in place.
func TestOwnWindowIsNotRead(t *testing.T) {
	a, m := selectingMonitor(t, "bar", "attention works")
	m.selfPID = 7
	sys := m.desktop.(*fakeDesktop)

	m.handle(selectionGesture{})

	if a.currentBar() != nil {
		t.Error("the bar showed for the app's own window")
	}
	if sys.calls != 0 {
		t.Errorf("copied %d times in the app's own window", sys.calls)
	}
	if _, _, _, d := m.lastSeen(); d != "是本应用的窗口" {
		t.Errorf("decision = %q", d)
	}
}

// TestNoGestureWhileOff reads nothing when monitoring is off, though the
// pointer watch still runs for the bar and the card.
func TestNoGestureWhileOff(t *testing.T) {
	_, m := selectingMonitor(t, "bar", "attention works")
	m.running = false
	at := mygo.Point{X: 100, Y: 200}
	m.pointer = func() (mygo.Point, bool) { return at, true }
	now := time.Now()
	m.watchMouse(true, now, false)
	at = mygo.Point{X: 200, Y: 200}
	if _, ok := m.watchMouse(false, now.Add(400*time.Millisecond), false); ok {
		t.Error("a drag counted as a selection with monitoring off")
	}
}

// TestPressAwayClosesTheCardWithMonitoringOff keeps the card from staying up
// when monitoring is off: the pointer watch still sees the press beside it.
func TestPressAwayClosesTheCardWithMonitoringOff(t *testing.T) {
	a := newApp(config.Load())
	testProvider(t, a)
	sys := &fakeDesktop{app: desktop.App{PID: 7, Name: "Safari"}}
	m := newMonitor(a, sys)
	a.monitor = m
	a.openResultCard(barSelection{Text: "The study shows that attention works.", App: "Safari", PID: 7}, false)
	if a.currentCard() == nil {
		t.Fatal("no card")
	}

	now := time.Now()
	m.tick(now) // the button is up: the card stays
	if a.currentCard() == nil {
		t.Fatal("the card closed with no press")
	}
	sys.mouseDown = true
	m.tick(now.Add(pointerEvery))
	if a.currentCard() != nil {
		t.Error("a press away from the card left it up")
	}
}

// TestOtherAppClosesTheCardWithMonitoringOff takes the card away when
// another app comes to the front, monitoring on or off.
func TestOtherAppClosesTheCardWithMonitoringOff(t *testing.T) {
	a := newApp(config.Load())
	testProvider(t, a)
	sys := &fakeDesktop{app: desktop.App{PID: 7, Name: "Safari"}}
	m := newMonitor(a, sys)
	a.openResultCard(barSelection{Text: "The study shows that attention works.", App: "Safari", PID: 7}, false)

	m.tick(time.Now())
	if a.currentCard() == nil {
		t.Fatal("the card closed while its app was in front")
	}
	sys.app = desktop.App{PID: 99, Name: "Notes"}
	m.tick(time.Now().Add(frontEvery))
	if a.currentCard() != nil {
		t.Error("the card stayed after another app came forward")
	}
}

// TestClipboardAnswersAtThePointer opens the card for text that came from
// outside a selection, and keeps where it came from for the history.
func TestClipboardAnswersAtThePointer(t *testing.T) {
	a := newApp(config.Load())
	testProvider(t, a)
	a.answerAtPointer("The study shows that attention works.", "", "paste")

	card := a.currentCard()
	if card == nil {
		t.Fatal("no card")
	}
	if card.Item.Source != "paste" || !card.Item.inCard {
		t.Errorf("item source=%q inCard=%v", card.Item.Source, card.Item.inCard)
	}
}

// TestReadSelectionTakesGluedTextAsItIs keeps a web page's selection as the
// accessibility API reads it, even where a heading runs into the line under
// it: the selection is never copied to recover the line break.
func TestReadSelectionTakesGluedTextAsItIs(t *testing.T) {
	sys := &fakeDesktop{copied: "The basics\nGet done ahead of Claude."}
	m := &monitor{desktop: sys}
	web := fakeTarget{text: desktop.Text{Value: "The basicsGet done ahead of Claude.", Role: "AXWebArea"}}

	if got := m.readSelection(web); got != "The basicsGet done ahead of Claude." {
		t.Errorf("selection = %q", got)
	}
	if sys.calls != 0 {
		t.Errorf("copied %d times, want 0", sys.calls)
	}
}
