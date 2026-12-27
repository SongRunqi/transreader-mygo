package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/net/websocket"

	"transreader-go/internal/config"
)

func TestSecMSGECRoundsToFiveMinutes(t *testing.T) {
	at := time.Date(2026, 12, 27, 6, 31, 12, 0, time.UTC)
	s := at.Unix() + winEpoch
	s -= s % 300
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d%s", s*10_000_000, edgeTTSToken)))
	want := strings.ToUpper(hex.EncodeToString(sum[:]))
	if got := secMSGEC(at); got != want {
		t.Fatalf("token %s, want %s", got, want)
	}
	if secMSGEC(at) != secMSGEC(at.Add(2*time.Minute)) || secMSGEC(at) == secMSGEC(at.Add(5*time.Minute)) {
		t.Fatal("the token does not follow five-minute steps")
	}
}

func TestEdgeSSML(t *testing.T) {
	got := edgeSSML("en-GB-RyanNeural", -20, "Tom & Jerry <3\n'hi'")
	for _, want := range []string{
		"Microsoft Server Speech Text to Speech Voice (en-GB, RyanNeural)",
		"rate='-20%'",
		"Tom &amp; Jerry &lt;3 &apos;hi&apos;",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %s", want, got)
		}
	}
	if !strings.Contains(edgeSSML("en-US-AriaNeural", 0, "x"), "rate='+0%'") {
		t.Error("rate 0 is not +0%")
	}
}

func TestSpeechPieces(t *testing.T) {
	long := "Word " + strings.Repeat("word ", 300) + "end."
	pieces := speechPieces("Short one. Another short one. "+long, 200)
	for _, p := range pieces {
		if len([]rune(p)) > 200 {
			t.Fatalf("a piece of %d runes", len([]rune(p)))
		}
	}
	if pieces[0] != "Short one. Another short one." {
		t.Fatalf("first piece %q", pieces[0])
	}
	if got := strings.Join(pieces, " "); strings.Join(strings.Fields(got), " ") != strings.Join(strings.Fields("Short one. Another short one. "+long), " ") {
		t.Fatal("pieces lose words")
	}
}

// fakeEdgeTTS is the Read Aloud service: it checks the query and the two
// messages, then sends the audio in two binary messages and ends the turn.
type fakeEdgeTTS struct {
	mu    sync.Mutex
	ssml  string
	query string
	conns int
}

func newFakeEdgeTTS(t *testing.T) *fakeEdgeTTS {
	t.Helper()
	f := &fakeEdgeTTS{}
	srv := httptest.NewServer(websocket.Handler(func(ws *websocket.Conn) {
		f.mu.Lock()
		f.conns++
		f.query = ws.Request().URL.RawQuery
		f.mu.Unlock()
		var cfgMsg, ssml string
		if websocket.Message.Receive(ws, &cfgMsg) != nil || !strings.Contains(cfgMsg, "Path:speech.config") {
			return
		}
		if websocket.Message.Receive(ws, &ssml) != nil {
			return
		}
		f.mu.Lock()
		f.ssml = ssml
		f.mu.Unlock()
		websocket.Message.Send(ws, "X-RequestId:1\r\nPath:turn.start\r\n\r\n{}")
		for _, part := range []string{"ID3", "MP3"} {
			head := "X-RequestId:1\r\nContent-Type:audio/mpeg\r\nPath:audio"
			msg := make([]byte, 2, 2+len(head)+len(part))
			binary.BigEndian.PutUint16(msg, uint16(len(head)))
			msg = append(append(msg, head...), part...)
			websocket.Message.Send(ws, msg)
		}
		websocket.Message.Send(ws, "X-RequestId:1\r\nPath:turn.end\r\n\r\n{}")
	}))
	t.Cleanup(srv.Close)
	old := edgeTTSURL
	edgeTTSURL = "ws" + strings.TrimPrefix(srv.URL, "http") + edgeTTSPath
	t.Cleanup(func() { edgeTTSURL = old })
	bingSpeech.mu.Lock()
	bingSpeech.audio, bingSpeech.order = map[string][]byte{}, nil
	bingSpeech.mu.Unlock()
	return f
}

func TestBingSpeakReadsTheAudio(t *testing.T) {
	f := newFakeEdgeTTS(t)
	cfg := &config.Config{TTS: config.TTSBing, TTSVoice: "en-US-GuyNeural", TTSRate: 20}
	c := testClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	got, err := c.bingSpeak(ctx, cfg, "Hello there.")
	if err != nil || string(got) != "ID3MP3" {
		t.Fatalf("audio %q, %v", got, err)
	}
	f.mu.Lock()
	ssml, query := f.ssml, f.query
	f.mu.Unlock()
	for _, want := range []string{"Path:ssml", "(en-US, GuyNeural)", "rate='+20%'", "Hello there."} {
		if !strings.Contains(ssml, want) {
			t.Errorf("missing %q in %s", want, ssml)
		}
	}
	for _, want := range []string{"TrustedClientToken=" + edgeTTSToken, "Sec-MS-GEC=", "ConnectionId="} {
		if !strings.Contains(query, want) {
			t.Errorf("missing %q in %s", want, query)
		}
	}
	// The same words again come from the cache.
	if _, err := c.bingSpeak(ctx, cfg, "Hello there."); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.conns != 1 {
		t.Fatalf("%d connections for the same words", f.conns)
	}
}

func TestEdgeAudioChunkSkipsOtherMessages(t *testing.T) {
	head := "Path:audio.metadata"
	msg := make([]byte, 2)
	binary.BigEndian.PutUint16(msg, uint16(len(head)))
	msg = append(append(msg, head...), "x"...)
	if _, ok := edgeAudioChunk(msg); ok {
		t.Fatal("metadata read as audio")
	}
	if _, ok := edgeAudioChunk([]byte{0xff, 0xff, 'a'}); ok {
		t.Fatal("a bad length read as audio")
	}
}
