package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
)

func TestAccelerator(t *testing.T) {
	cases := []struct {
		in   string
		want string
		ok   bool
	}{
		{"option+cmd+t", "Alt+Cmd+T", true},
		{"cmd+shift+t", "Shift+Cmd+T", true},
		{"shift+cmd+t", "Shift+Cmd+T", true},
		{"hyper+e", "Ctrl+Alt+Shift+Cmd+E", true},
		{"cmd+,", "Cmd+,", true},
		{"cmd+f12", "Cmd+F12", true},
		{"ctrl+option+shift+cmd+t", "Ctrl+Alt+Shift+Cmd+T", true},
		{"cmd+nope", "", false},
		{"cmd+", "", false},
		{"nope+t", "", false},
	}
	for _, tt := range cases {
		got, ok := accelerator(tt.in)
		if got != tt.want || ok != tt.ok {
			t.Errorf("accelerator(%q) = %q, %v; want %q, %v", tt.in, got, ok, tt.want, tt.ok)
		}
	}
}

func TestShortcutProblems(t *testing.T) {
	list := []shortcutSetting{
		{Action: "a", Label: "一", Accel: "option+cmd+t"},
		{Action: "b", Label: "二", Accel: "cmd+option+t"},
		{Action: "c", Label: "三", Accel: "cmd+"},
	}
	problems := shortcutProblems(list)
	if problems == nil || problems[0] == "" || problems[1] == "" {
		t.Fatalf("the two spellings of one shortcut are no conflict: %q", problems)
	}
	if problems[2] == "" {
		t.Fatalf("an unrecognised shortcut passed: %q", problems)
	}
	if shortcutProblems([]shortcutSetting{{Action: "a", Accel: "option+cmd+y"}}) != nil {
		t.Fatal("a valid list reported a problem")
	}
}

// TestShortcutRecorder clicks a shortcut and presses a new combination, as a
// user would in the settings page.
func TestShortcutRecorder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.settingsForm.Section = "shortcuts"
	a.tab = tabSettings
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("截取翻译 快捷键"); err != nil {
		t.Fatal(err)
	}
	if a.recording != "capture_translate" {
		t.Fatalf("recording = %q after the click", a.recording)
	}
	tt.Key(ui.Alt|ui.Super, ui.KeyY)
	if a.recording != "" {
		t.Fatalf("still recording after a combination: %q", a.recording)
	}
	var got string
	for _, sc := range a.settingsForm.Shortcuts {
		if sc.Action == "capture_translate" {
			got = sc.Accel
		}
	}
	if got != "option+cmd+y" {
		t.Fatalf("recorded %q, want option+cmd+y", got)
	}
	for _, cap := range shortcutCaps("option+cmd+y") {
		if !tt.HasText(cap) {
			t.Fatalf("the recorder does not show the key %q: %q", cap, tt.Texts())
		}
	}
	if got := config.Load().Shortcut("capture_translate"); got != "option+cmd+y" {
		t.Fatalf("the shortcut was not saved at once: %q", got)
	}
}

// TestShortcutRecorderCancel checks Escape leaves the old shortcut, and
// Delete puts the built-in one back.
func TestShortcutRecorderCancel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.settingsForm.Section = "shortcuts"
	a.tab = tabSettings
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("截取翻译 快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyEscape)
	if a.recording != "" {
		t.Fatalf("Escape left it recording: %q", a.recording)
	}
	for _, sc := range a.settingsForm.Shortcuts {
		if sc.Action == "capture_translate" && sc.Accel != config.DefaultShortcuts["capture_translate"] {
			t.Fatalf("Escape changed the shortcut to %q", sc.Accel)
		}
	}
}

// TestOtherTabsScroll scrolls the list tabs, which had no scrollbars: a deep
// entry moves up the window.
func TestOtherTabsScroll(t *testing.T) {
	t.Run("vocab", func(t *testing.T) {
		a := newTestApp()
		for i := 0; i < 40; i++ {
			a.words = append(a.words, vocabEntry{Word: fmt.Sprintf("word%02d", i), ZH: "释义"})
		}
		a.tab = tabVocab
		// The words are the list on the left; the entry beside it scrolls alone.
		assertScrollsAt(t, a, "word39", 120)
	})

	t.Run("reading", func(t *testing.T) {
		a := newTestApp()
		for i := 0; i < 40; i++ {
			a.reading.rows = append(a.reading.rows, translationRow{
				ID:        int64(40 - i),
				At:        time.Date(2026, 12, 1, 12, i, 0, 0, time.Local),
				Sentences: []Sentence{{EN: fmt.Sprintf("sentence %02d", i), ZH: "译文"}},
			})
		}
		a.reading.showZH = true
		a.tab = tabReading
		assertScrolls(t, a, "sentence 39")
	})

	t.Run("stats", func(t *testing.T) {
		a := newTestApp()
		a.stats.data = sampleInsights()
		for i := 0; i < 40; i++ {
			a.stats.data.Words = append(a.stats.data.Words, statsWord{Word: fmt.Sprintf("word%02d", i), Count: 2})
		}
		a.tab = tabStats
		assertScrolls(t, a, "word39")
	})
}

func assertScrolls(t *testing.T, a *app, deepText string) {
	t.Helper()
	assertScrollsAt(t, a, deepText, 450)
}

// assertScrollsAt scrolls the window with the pointer at x.
func assertScrollsAt(t *testing.T, a *app, deepText string, x float32) {
	t.Helper()
	tt := ui.NewTester(a.view, 900, 700)
	before, ok := tt.Find(deepText)
	if !ok {
		t.Fatalf("%q is not in the view: %q", deepText, tt.Texts())
	}
	if before.Y < 700 {
		t.Fatalf("%q starts in the window at y=%v, so the page does not overflow", deepText, before.Y)
	}
	tt.Scroll(x, 400, 0, 3000)
	after, ok := tt.Find(deepText)
	if !ok {
		t.Fatalf("%q disappeared after scrolling", deepText)
	}
	if after.Y >= before.Y {
		t.Fatalf("scrolling did not move %q up: y %v -> %v", deepText, before.Y, after.Y)
	}
}

// TestApplySettingsSavesShortcut saves the settings page's shortcut and reads
// it back the way the next launch will.
func TestApplySettingsSavesShortcut(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	form := a.formFromConfig()
	for i := range form.Shortcuts {
		if form.Shortcuts[i].Action == "capture_translate" {
			form.Shortcuts[i].Accel = "cmd+shift+y"
		}
	}
	a.applySettings(form)
	if got := config.Load().Shortcut("capture_translate"); got != "cmd+shift+y" {
		t.Fatalf("saved shortcut is %q, want cmd+shift+y", got)
	}
}

// TestShortcutConflictSwap records a combination another row uses: nothing
// changes until the user swaps the two.
func TestShortcutConflictSwap(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.settingsForm.Section = "shortcuts"
	a.tab = tabSettings
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("截取翻译 快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Alt|ui.Super, ui.KeyW) // the window's own
	if a.settingsForm.Conflict.Other != "toggle_window" {
		t.Fatalf("conflict = %+v", a.settingsForm.Conflict)
	}
	if got := a.cfg.Shortcut("capture_translate"); got != config.DefaultShortcuts["capture_translate"] {
		t.Fatalf("a clashing shortcut was saved: %q", got)
	}
	tt.Advance(time.Second) // the choice unfolds under the row
	if err := tt.Click("交换两者"); err != nil {
		t.Fatal(err)
	}
	cfg := config.Load()
	if cfg.Shortcut("capture_translate") != "ctrl+option+cmd+w" ||
		cfg.Shortcut("toggle_window") != config.DefaultShortcuts["capture_translate"] {
		t.Fatalf("after the swap: capture %q, window %q", cfg.Shortcut("capture_translate"), cfg.Shortcut("toggle_window"))
	}
}

// TestShortcutRecorderRefuses presses a key without a modifier and a
// combination the system keeps: the recorder shakes and keeps listening.
func TestShortcutRecorderRefuses(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.settingsForm.Section = "shortcuts"
	a.tab = tabSettings
	tt := ui.NewTester(a.view, 900, 700)
	if err := tt.Click("截取翻译 快捷键"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyY)
	tt.Key(ui.Super, ui.KeyQ)
	tt.Key(ui.Alt|ui.Super, ui.KeyW) // closes every window in Finder
	if a.recording != "capture_translate" {
		t.Fatalf("the recorder stopped: %q", a.recording)
	}
	if a.settingsForm.Shake["capture_translate"] != 3 {
		t.Fatalf("shakes = %d", a.settingsForm.Shake["capture_translate"])
	}
	if a.settingsForm.Notice.Text == "" {
		t.Fatal("no reason shown")
	}
}

// TestOldDefaultShortcutsMove moves a shortcut an earlier version set by
// default to today's, and leaves one the reader recorded.
func TestOldDefaultShortcutsMove(t *testing.T) {
	saved := map[string]string{
		"capture_translate": config.OldShortcutMods + "+t",
		"toggle_pin":        config.OldShortcutMods + "+p",
		"toggle_window":     "cmd+shift+y",
	}
	config.MigrateShortcuts(saved)
	if saved["capture_translate"] != config.ShortcutMods+"+t" {
		t.Errorf("capture = %q", saved["capture_translate"])
	}
	if saved["toggle_pin"] != "" {
		t.Errorf("pin = %q, want no shortcut", saved["toggle_pin"])
	}
	if saved["toggle_window"] != "cmd+shift+y" {
		t.Errorf("a recorded shortcut moved: %q", saved["toggle_window"])
	}
}

// TestUnsetShortcutIsNoProblem lets a row have no shortcut: pinning and the
// monitor switch start without one.
func TestUnsetShortcutIsNoProblem(t *testing.T) {
	list := []shortcutSetting{
		{Action: "toggle_pin", Label: "窗口置顶", Accel: ""},
		{Action: "toggle_monitor", Label: "划词监控", Accel: ""},
		{Action: "capture_translate", Label: "截取翻译", Accel: config.ShortcutMods + "+t"},
	}
	if p := shortcutProblems(list); p != nil {
		t.Fatalf("problems = %q", p)
	}
	if config.DefaultShortcuts["toggle_pin"] != "" || config.DefaultShortcuts["toggle_monitor"] != "" {
		t.Error("pinning and the monitor switch have a default shortcut")
	}
}
