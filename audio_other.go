//go:build !windows

package main

import (
	"errors"
	"os/exec"
)

// hideConsole does nothing here: only Windows opens a console for a child.
func hideConsole(*exec.Cmd) {}

// playRecording plays a downloaded recording with the system's player.
func (a *app) playRecording(path string) error {
	return a.audio.play("afplay", path)
}

// speakWord says a word with the system voice: Samantha, the voice the
// Python version used, or the default voice when she is not installed.
func (a *app) speakWord(word string) error {
	err := a.audio.play("say", "-v", "Samantha", word)
	if err == nil || errors.Is(err, errSuperseded) {
		return err
	}
	return a.audio.play("say", word)
}
