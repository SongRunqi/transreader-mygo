package main

import (
	"net/http"
	"testing"

	"github.com/egoist/mygo/ui"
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
