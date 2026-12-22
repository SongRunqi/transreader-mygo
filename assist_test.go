package main

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"transreader-go/internal/config"
	"transreader-go/modules/desktop"
)

// TestWritingAssistCorrectsEnglish drives TextEdit: it types a sentence with a
// mistake, runs the writing assist on the selection, and reads the result
// back. TR_DESKTOP=1 runs it, since it types into another app.
func TestWritingAssistCorrectsEnglish(t *testing.T) {
	if os.Getenv("TR_DESKTOP") != "1" {
		t.Skip("set TR_DESKTOP=1 to drive TextEdit")
	}
	cfg := config.Load()
	cfg.DisplayMode = config.DisplayAnalyze
	run := func(script string) {
		cmd := exec.Command("osascript", "-e", script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("osascript: %v (%s)", err, out)
		}
	}
	run(`tell application "TextEdit" to activate`)
	run(`tell application "TextEdit" to make new document`)
	time.Sleep(800 * time.Millisecond)

	sys, err := desktop.NewSystem()
	if err != nil {
		t.Fatal(err)
	}
	app, err := sys.FocusedApp()
	if err != nil {
		t.Fatal(err)
	}
	if app.Name != "TextEdit" {
		t.Fatalf("frontmost app is %q, want TextEdit", app.Name)
	}
	// Type the sentence, then select it, as a user would before a shortcut.
	if err := sys.TypeText(app.PID, "She go to the market yesterday."); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	if err := sys.SelectAll(app.PID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)

	client, err := newChatClient(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := newApp(cfg)
	a.client = client
	a.desktop = sys
	a.writingAssist()

	time.Sleep(500 * time.Millisecond)
	target, err := sys.FocusedTarget(app.PID)
	if err != nil {
		t.Fatal(err)
	}
	text, err := target.Text()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("after assist: %q", text.Value)
	if text.Value == "She go to the market yesterday." {
		t.Fatal("the text was not changed")
	}
	run(`tell application "TextEdit" to close front document saving no`)
}
