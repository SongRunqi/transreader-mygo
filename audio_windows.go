//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"

	"github.com/egoist/mygo/audio"
	_ "github.com/egoist/mygo/audio/mp3"
)

// createNoWindow keeps a console program from opening a console window.
const createNoWindow = 0x08000000

// hideConsole runs a console program, as PowerShell, without its window.
func hideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// playRecording plays a downloaded recording in the app itself: Windows has no
// command-line player as macOS's afplay.
func (a *app) playRecording(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	snd, err := audio.DecodeSound(data)
	if err != nil {
		return err
	}
	p := snd.NewPlayer()
	ended := make(chan struct{})
	off := p.OnEnd(func() { close(ended) })
	stopped := make(chan struct{})
	gen := a.audio.begin(func() {
		p.Close()
		close(stopped)
	})
	p.Play()
	if err := audio.Err(); err != nil {
		off()
		p.Close()
		return a.audio.done(gen, err)
	}
	select {
	case <-ended:
	case <-stopped:
	}
	off()
	p.Close()
	return a.audio.done(gen, nil)
}

// speakScript says the word in $env:TR_SPEAK with the system voice: an
// English one when Windows has it, its default voice otherwise. The word goes
// through the environment, never the script, so no word can run as code.
const speakScript = `Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
$v = $s.GetInstalledVoices() | Where-Object { $_.Enabled -and $_.VoiceInfo.Culture.Name -like 'en-*' } | Select-Object -First 1
if ($v) { $s.SelectVoice($v.VoiceInfo.Name) }
$s.Speak($env:TR_SPEAK)`

// speakWord says a word with the Windows voice.
func (a *app) speakWord(word string) error {
	return a.audio.playEnv([]string{"TR_SPEAK=" + word},
		"powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", speakScript)
}
