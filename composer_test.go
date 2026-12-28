package main

import (
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
	"transreader-go/internal/config"
)

// composerApp is a test app whose provider is a local server that answers
// nothing useful, so what the input sends goes nowhere.
func composerApp(t *testing.T) *app {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("TR_CONFIG_DIR", t.TempDir())
	cfg := retryProvider(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "test", http.StatusBadRequest)
	})
	a := newTestApp()
	a.cfg.Provider, a.cfg.APIKeys = cfg.Provider, cfg.APIKeys
	client, err := newChatClient(a.cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.client = client
	return a
}

// composerTester shows the translation tab with the input focused.
func composerTester(t *testing.T, a *app) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("要翻译的英文"); err != nil {
		t.Fatalf("click input: %v", err)
	}
	return tt
}

func TestComposerSendsOnEnter(t *testing.T) {
	a := composerApp(t)
	tt := composerTester(t, a)
	tt.Type("Cats sleep a lot.")
	tt.Key(0, ui.KeyEnter)
	a.cancelAll()
	tt.Frame()

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.items) != 1 {
		t.Fatalf("items %d, want 1", len(a.items))
	}
	it := a.items[0]
	if it.Source != sourceInput || it.Kind != kindTranslation || it.Text != "Cats sleep a lot." || it.SourceApp != inputApp {
		t.Fatalf("item %+v", it)
	}
	if a.compose.draft != "" {
		t.Fatalf("draft %q left after sending", a.compose.draft)
	}
	if len(a.compose.history) != 1 || a.compose.history[0] != "Cats sleep a lot." {
		t.Fatalf("history %q", a.compose.history)
	}
}

func TestComposerLooksUpOneWord(t *testing.T) {
	a := composerApp(t)
	tt := composerTester(t, a)
	tt.Type("serendipity")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.items) != 1 || a.items[0].Kind != kindWord || a.items[0].Source != sourceInput {
		t.Fatalf("items %+v", a.items)
	}
}

func TestComposerShiftEnterBreaksTheLine(t *testing.T) {
	a := composerApp(t)
	tt := composerTester(t, a)
	tt.Type("one")
	tt.Key(ui.Shift, ui.KeyEnter)
	tt.Type("two")
	tt.Frame()
	if a.compose.draft != "one\ntwo" {
		t.Fatalf("draft %q", a.compose.draft)
	}
	if len(a.items) != 0 {
		t.Fatalf("Shift+Enter sent %d items", len(a.items))
	}
}

func TestComposerEnterOnBlankSendsNothing(t *testing.T) {
	a := composerApp(t)
	tt := composerTester(t, a)
	tt.Type("   ")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.items) != 0 {
		t.Fatalf("blank input sent %d items", len(a.items))
	}
}

func TestComposerUpAndDownStepThroughHistory(t *testing.T) {
	a := composerApp(t)
	a.compose.history = []string{"second one.", "first one."}
	tt := composerTester(t, a)

	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.compose.draft != "second one." {
		t.Fatalf("after Up: %q", a.compose.draft)
	}
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.compose.draft != "first one." {
		t.Fatalf("after Up Up: %q", a.compose.draft)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.compose.draft != "second one." {
		t.Fatalf("after Down: %q", a.compose.draft)
	}
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if a.compose.draft != "" {
		t.Fatalf("after Down Down: %q", a.compose.draft)
	}
}

func TestComposerUpKeepsWhatIsBeingTyped(t *testing.T) {
	a := composerApp(t)
	a.compose.history = []string{"old text."}
	tt := composerTester(t, a)
	tt.Type("new")
	tt.Key(0, ui.KeyUp)
	tt.Frame()
	if a.compose.draft != "new" {
		t.Fatalf("Up replaced typed text: %q", a.compose.draft)
	}
}

func TestComposerEscapeClears(t *testing.T) {
	a := composerApp(t)
	tt := composerTester(t, a)
	tt.Type("never mind")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.compose.draft != "" {
		t.Fatalf("draft %q after Escape", a.compose.draft)
	}
}

func TestRememberInput(t *testing.T) {
	h := rememberInput([]string{"b", "a"}, "a")
	if len(h) != 2 || h[0] != "a" || h[1] != "b" {
		t.Fatalf("history %q", h)
	}
	long := make([]string, composerMaxHistory)
	for i := range long {
		long[i] = string(rune('A' + i%26))
	}
	if got := rememberInput(long, "new"); len(got) > composerMaxHistory || got[0] != "new" {
		t.Fatalf("len %d first %q", len(got), got[0])
	}
}

func TestSourceLabel(t *testing.T) {
	for _, c := range []struct {
		it   item
		want string
	}{
		{item{Source: sourceInput}, "输入"},
		{item{Source: sourceInput, SourceApp: inputApp}, "输入"},
		{item{Source: "selection", SourceApp: "Safari"}, "划词 · Safari"},
		{item{Source: "ocr"}, "截图"},
		{item{Source: "popclip", SourceApp: "PopClip"}, "PopClip"},
		{item{Source: "unknown"}, ""},
	} {
		if got := sourceLabel(&c.it); got != c.want {
			t.Errorf("%+v: %q, want %q", c.it, got, c.want)
		}
	}
}

func TestResultsShowSourceChip(t *testing.T) {
	a := newTestApp()
	a.items = []*item{{ID: 1, Kind: kindTranslation, Text: "Hi.", Source: sourceInput, Status: "done",
		cards: []*cardPart{{done: true, s: Sentence{EN: "Hi.", ZH: "你好。"}}}}}
	tt := ui.NewTester(a.view, 900, 700)
	if !tt.HasText("输入") {
		t.Fatalf("texts %q", tt.Texts())
	}
}

// TestComposerLayoutFitsTheWidth checks that the row under the input gives up
// its words, then the usage's place, then the switch's long labels, and that
// what it keeps fits: the default window used to squeeze the buttons' words
// into one character a line and push the send button out of the box.
func TestComposerLayoutFitsTheWidth(t *testing.T) {
	usage := "DeepL 剩余 142.2 万字符"
	for _, c := range []struct {
		window float32
		usage  string
		want   barLayout
	}{
		{900, usage, barLayout{labels: true, usageInRow: true}},
		{600, usage, barLayout{labels: true, usageInRow: true}},
		{480, usage, barLayout{}},
		{370, usage, barLayout{}},
		{300, usage, barLayout{shortSwitch: true}},
		{370, "", barLayout{usageInRow: true}},
		{480, "", barLayout{labels: true, usageInRow: true}},
	} {
		if got := composerLayout(composerInnerWidth(c.window), c.usage, true); got != c.want {
			t.Errorf("window %v usage %q: %+v, want %+v", c.window, c.usage, got, c.want)
		}
	}
	if got := composerLayout(composerInnerWidth(300), "", false); !got.labels {
		t.Errorf("without a switch a narrow window keeps the words: %+v", got)
	}
}

// TestComposerRowWordsStayOnOneLine draws the input at the width of the
// default window, with DeepL's usage showing, and checks that each word of the
// row is drawn whole on one line inside the input.
func TestComposerRowWordsStayOnOneLine(t *testing.T) {
	a := composerApp(t)
	a.cfg.DeepLKeys = []string{"k:fx"}
	a.cfg.Engine = config.EngineDeepL
	deeplKeys.mu.Lock()
	*deeplKeys.state("k:fx") = deeplKeyState{Known: true, Limit: 2000000, Count: 578000}
	deeplKeys.mu.Unlock()
	t.Cleanup(func() {
		deeplKeys.mu.Lock()
		delete(deeplKeys.states, "k:fx")
		deeplKeys.mu.Unlock()
	})
	for _, w := range []int{370, 600, 900} {
		tt := ui.NewTester(a.view, w, 700)
		for _, want := range []string{"DeepL 剩余 142.2 万字符", "DeepL"} {
			if !tt.HasText(want) {
				t.Errorf("width %d: missing %q in %q", w, want, tt.Texts())
			}
		}
	}
}

// The 查询 shortcut opens the translation tab from another one, with the
// cursor in the input, so what is typed next goes there.
func TestOpenInputFocusesTheInputFromAnotherTab(t *testing.T) {
	a := composerApp(t)
	a.tab = tabVocab
	tt := ui.NewTester(a.view, 900, 700)
	if tt.Focused("要翻译的英文") {
		t.Fatal("input focused before the shortcut")
	}
	a.openInput()
	tt.Frame()
	if a.tab != tabResults {
		t.Fatalf("tab %d, want the translation tab", a.tab)
	}
	if !tt.Focused("要翻译的英文") {
		t.Fatal("input not focused after the shortcut")
	}
	tt.Type("hello")
	if a.compose.draft != "hello" {
		t.Fatalf("draft %q, want what was typed", a.compose.draft)
	}
}

// A window that was hidden gets the cursor in its input once it shows.
func TestOpenInputWaitsForAHiddenWindow(t *testing.T) {
	a := composerApp(t)
	tt := ui.NewTester(a.view, 900, 700)
	tt.SetWindowHidden(true)
	a.openInput()
	tt.Frame()
	tt.SetWindowHidden(false)
	tt.Frame()
	if !tt.Focused("要翻译的英文") {
		t.Fatal("input not focused once the window showed")
	}
}

// Pressing it again with the input focused keeps the text being typed.
func TestOpenInputKeepsTheDraft(t *testing.T) {
	a := composerApp(t)
	tt := composerTester(t, a)
	tt.Type("half a sent")
	a.openInput()
	tt.Frame()
	if !tt.Focused("要翻译的英文") || a.compose.draft != "half a sent" {
		t.Fatalf("focused %v, draft %q", tt.Focused("要翻译的英文"), a.compose.draft)
	}
	tt.Type("ence")
	if a.compose.draft != "half a sentence" {
		t.Fatalf("draft %q", a.compose.draft)
	}
}
