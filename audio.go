package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"transreader-go/internal/config"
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
	// asked counts the sounds asked for, so a voice that took a while to
	// make is not played after the reader asked for another.
	asked int
}

// ask notes that a sound is asked for, returning its number.
func (p *audioPlayer) ask() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.asked++
	return p.asked
}

// stale reports whether a sound asked for after n has come.
func (p *audioPlayer) stale(n int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.asked != n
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

// pronounce plays a word or a passage aloud in the background: with Bing's
// voice when the settings pick it, else the dictionary's recording when there
// is one, and the system voice otherwise.
func (a *app) pronounce(w wordResult) {
	word := strings.TrimSpace(w.Word)
	if word == "" {
		return
	}
	recording := w.Audio
	if recording == "" {
		recording = audioURLFor(word)
	}
	n := a.audio.ask()
	bing := a.cfg.BingTTS() && a.client != nil
	cfg := *a.cfg
	go func() {
		if bing {
			err := a.speakBing(&cfg, word, n)
			if err == nil || errors.Is(err, errSuperseded) {
				a.mu.Lock()
				a.ttsError = ""
				a.mu.Unlock()
				return
			}
			// The usual voice reads instead, and the reader learns why.
			log.Printf("tts: bing failed: %v", err)
			a.mu.Lock()
			a.ttsError = err.Error()
			a.mu.Unlock()
			a.setStatus("必应语音不可用，改用系统语音：" + err.Error())
		}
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

// speakBing has Bing's voice read text and plays it, unless another sound
// was asked for while the voice was being made.
func (a *app) speakBing(cfg *config.Config, text string, n int) error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	mp3, err := a.client.bingSpeak(ctx, cfg, text)
	if err != nil {
		return err
	}
	if a.audio.stale(n) {
		return errSuperseded
	}
	path, err := writeTempAudio(mp3)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	return a.playRecording(path)
}

// writeTempAudio puts an MP3 in a temporary file, which the player opens.
func writeTempAudio(mp3 []byte) (string, error) {
	f, err := os.CreateTemp("", "transreader-voice-*.mp3")
	if err != nil {
		return "", err
	}
	name := f.Name()
	if _, err := f.Write(mp3); err != nil {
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
