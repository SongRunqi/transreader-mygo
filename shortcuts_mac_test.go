//go:build !windows

package main

import (
	"testing"

	"transreader-go/internal/config"
)

// TestMacSystemShortcuts refuses the Option+Command combinations that macOS,
// Finder and Safari use, and lets today's defaults through.
func TestMacSystemShortcuts(t *testing.T) {
	for _, taken := range []string{"option+cmd+w", "cmd+option+m", "option+cmd+v", "option+cmd+t"} {
		if systemShortcutProblem(taken) == "" {
			t.Errorf("%s passed", taken)
		}
	}
	for action, accel := range config.DefaultShortcuts {
		if accel != "" && systemShortcutProblem(accel) != "" {
			t.Errorf("the default for %s, %s, is refused", action, accel)
		}
	}
}
