package main

import (
	"os"
	"testing"
	"time"

	"transreader-go/modules/desktop"
)

// TestDesktopTypes types into TextEdit and reads the text back through the
// accessibility API. It runs only with TR_DESKTOP=1, since it drives the
// user's screen.
func TestDesktopTypes(t *testing.T) {
	if os.Getenv("TR_DESKTOP") != "1" {
		t.Skip("set TR_DESKTOP=1 to drive TextEdit")
	}
	sys, err := desktop.NewSystem()
	if err != nil {
		t.Fatal(err)
	}
	if !sys.Trusted(desktop.Accessibility) {
		t.Fatal("no accessibility permission")
	}
	app, err := sys.FocusedApp()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("frontmost app: %+v", app)

	if err := sys.TypeText(app.PID, "Hello from TransReader."); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)

	target, err := sys.FocusedTarget(app.PID)
	if err != nil {
		t.Fatal(err)
	}
	text, err := target.Text()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("role=%s value=%q whole=%v", text.Role, text.Value, text.WholeValue)
	if text.Value != "Hello from TransReader." {
		t.Fatalf("text = %q", text.Value)
	}

	// Replacing the whole value goes through the accessibility API.
	if err := target.Replace("Replaced by the accessibility API.", true); err != nil {
		t.Logf("AX replace refused (expected in some apps): %v", err)
	} else {
		time.Sleep(200 * time.Millisecond)
		after, err := target.Text()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("after replace: %q", after.Value)
	}
}
