package main

import (
	"os"
	"path/filepath"
	"testing"

	"transreader-go/internal/config"
)

// TestInstallPopClip copies the bundled extension where PopClip looks for it,
// into a temporary home.
func TestInstallPopClip(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	a := newApp(config.Load())
	a.installPopClip()

	target := filepath.Join(home, "Library", "Application Support", "PopClip", "Extensions",
		"TransReader.popclipext", "transreader.sh")
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("script not installed: %v", err)
	}
	if len(data) == 0 {
		t.Fatal("script is empty")
	}
	for _, want := range []string{"api/translate", "15487"} {
		if !contains(string(data), want) {
			t.Errorf("script lacks %q", want)
		}
	}
}

func contains(s, sub string) bool { return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0) }
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
