package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// errSuperseded is a sound that another one cut off: the reader asked for a new
// word before the last one finished, which is not a failure to report.
var errSuperseded = errors.New("superseded")

// audioPlayer keeps one sound at a time: playing another stops the one before,
// as a reader clicking word after word expects.
type audioPlayer struct {
	mu   sync.Mutex
	stop func() // stops the sound playing now, nil when none plays
	gen  int
}

// begin stops the sound playing now and makes stop the way to stop the next
// one, returning its generation, which done compares.
func (p *audioPlayer) begin(stop func()) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.stop != nil {
		p.stop()
	}
	p.stop = stop
	p.gen++
	return p.gen
}

// done ends the sound of generation gen, telling one that a newer sound cut
// off apart from one that ended or failed on its own.
func (p *audioPlayer) done(gen int, err error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen != gen {
		return errSuperseded
	}
	p.stop = nil
	return err
}

// play runs the player and waits for it, telling a sound that a newer one cut
// off apart from one that failed.
func (p *audioPlayer) play(name string, args ...string) error {
	return p.playEnv(nil, name, args...)
}

// playEnv is play with env added to the player's environment.
func (p *audioPlayer) playEnv(env []string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	hideConsole(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	gen := p.begin(func() { _ = cmd.Process.Kill() })
	return p.done(gen, cmd.Wait())
}

// audioURLFor is Youdao's recording of a word, which the lookup uses and the
// vocabulary tab asks for again when the reader plays a saved word.
func audioURLFor(word string) string {
	return "https://dict.youdao.com/dictvoice?audio=" + url.QueryEscape(word) + "&type=2"
}

// pronounce plays a word aloud in the background: the dictionary's recording
// when there is one, the system voice otherwise.
func (a *app) pronounce(w wordResult) {
	word := strings.TrimSpace(w.Word)
	if word == "" {
		return
	}
	recording := w.Audio
	if recording == "" {
		recording = audioURLFor(word)
	}
	go func() {
		if recording != "" {
			if path, err := fetchAudio(recording); err == nil {
				played := a.playRecording(path)
				os.Remove(path)
				if played == nil || errors.Is(played, errSuperseded) {
					return
				}
			}
		}
		// The system voice says the word when the recording is missing or the
		// player cannot open it.
		if err := a.speakWord(word); err != nil && !errors.Is(err, errSuperseded) {
			a.setStatus("发音播放失败：" + err.Error())
		}
	}()
}

// fetchAudio downloads a recording to a temporary file, which the player opens.
func fetchAudio(link string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	f, err := os.CreateTemp("", "transreader-audio-*.mp3")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 4<<20)); err != nil {
		f.Close()
		os.Remove(name)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(name)
		return "", err
	}
	return name, nil
}
