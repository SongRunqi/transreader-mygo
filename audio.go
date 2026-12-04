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
	mu  sync.Mutex
	cmd *exec.Cmd
	gen int
}

// play runs the player and waits for it, telling a sound that a newer one cut
// off apart from one that failed.
func (p *audioPlayer) play(name string, args ...string) error {
	p.mu.Lock()
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		p.mu.Unlock()
		return err
	}
	p.cmd = cmd
	p.gen++
	gen := p.gen
	p.mu.Unlock()

	err := cmd.Wait()

	p.mu.Lock()
	defer p.mu.Unlock()
	if p.gen != gen {
		return errSuperseded
	}
	p.cmd = nil
	return err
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
				played := a.audio.play("afplay", path)
				os.Remove(path)
				if played == nil || errors.Is(played, errSuperseded) {
					return
				}
			}
		}
		// The system voice says the word when the recording is missing or the
		// player cannot open it.
		if err := a.audio.play("say", "-v", "Samantha", word); err != nil && !errors.Is(err, errSuperseded) {
			if fallback := a.audio.play("say", word); fallback != nil && !errors.Is(fallback, errSuperseded) {
				a.setStatus("发音播放失败：" + fallback.Error())
			}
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
