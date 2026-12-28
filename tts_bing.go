package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/websocket"

	"transreader-go/internal/config"
)

// Bing's voices are the neural voices Microsoft Edge reads pages aloud with,
// through its Read Aloud service. It takes no key: Edge proves itself with a
// token made from the time and a client id that is the same in every copy of
// Edge, which is what this file does too. It is not an official API, so it
// may change; when it fails the system voice reads instead.

const (
	edgeTTSHost  = "speech.platform.bing.com"
	edgeTTSPath  = "/consumer/speech/synthesize/readaloud/edge/v1"
	edgeTTSToken = "6A5AA1D4EAFF4E9FB37E23D68491D6F4"
	// edgeChromium is the Edge version the requests say they come from.
	edgeChromium = "143.0.3650.75"
	edgeOrigin   = "chrome-extension://jdiccldimpdaibmpdkjnbmckianbfold"
	// edgeAudioFormat is what the voice is sent back as: MP3, which afplay
	// and the Windows player both open.
	edgeAudioFormat = "audio-24khz-48kbitrate-mono-mp3"
	// winEpoch is the seconds from 1601, where Windows counts time from, to
	// 1970.
	winEpoch = 11644473600
)

// edgeTTSURL is the Read Aloud service; tests point it at a fake.
var edgeTTSURL = "wss://" + edgeTTSHost + edgeTTSPath

// BingVoice is one voice the settings page offers.
type BingVoice struct {
	ID    string // the short name, as en-US-AriaNeural
	Label string // what the reader sees
}

// BingVoices are the English voices offered, American first. Edge has many
// more; these are the ones that read English text well.
var BingVoices = []BingVoice{
	{"en-US-AriaNeural", "Aria · 美式 · 女"},
	{"en-US-JennyNeural", "Jenny · 美式 · 女"},
	{"en-US-AvaNeural", "Ava · 美式 · 女"},
	{"en-US-EmmaNeural", "Emma · 美式 · 女"},
	{"en-US-MichelleNeural", "Michelle · 美式 · 女"},
	{"en-US-GuyNeural", "Guy · 美式 · 男"},
	{"en-US-AndrewNeural", "Andrew · 美式 · 男"},
	{"en-US-BrianNeural", "Brian · 美式 · 男"},
	{"en-US-ChristopherNeural", "Christopher · 美式 · 男"},
	{"en-US-EricNeural", "Eric · 美式 · 男"},
	{"en-GB-SoniaNeural", "Sonia · 英式 · 女"},
	{"en-GB-LibbyNeural", "Libby · 英式 · 女"},
	{"en-GB-RyanNeural", "Ryan · 英式 · 男"},
	{"en-GB-ThomasNeural", "Thomas · 英式 · 男"},
	{"en-AU-NatashaNeural", "Natasha · 澳式 · 女"},
	{"en-AU-WilliamNeural", "William · 澳式 · 男"},
	{"en-CA-ClaraNeural", "Clara · 加拿大 · 女"},
	{"en-IN-NeerjaNeural", "Neerja · 印度 · 女"},
}

// voiceLabel is the label of a voice, or its short name when it is not in
// the list.
func voiceLabel(id string) string {
	for _, v := range BingVoices {
		if v.ID == id {
			return v.Label
		}
	}
	return id
}

// voiceByLabel is the voice a label names.
func voiceByLabel(label string) string {
	for _, v := range BingVoices {
		if v.Label == label {
			return v.ID
		}
	}
	return label
}

// edgeClockSkew is how far the server's clock is from ours, in seconds: the
// token is made from the time, and a clock that is off gets turned down.
var edgeClockSkew struct {
	mu  sync.Mutex
	sec int64
}

// secMSGEC is the token Edge sends with each request, in its second form:
// "<16 hex>-<64 hex>". The text hashed is the time, in 100-nanosecond steps
// from 1601 rounded down to five minutes, followed by the client id. The
// second half is the SHA-256 of Microsoft's copyright line and that text; the
// first is a 64-bit checksum of the text keyed by that hash. The time is
// worked out in floating point, as Edge does: the number it prints differs
// from exact integer arithmetic for some times.
func secMSGEC(now time.Time) string {
	edgeClockSkew.mu.Lock()
	skew := edgeClockSkew.sec
	edgeClockSkew.mu.Unlock()
	t := float64(now.UnixNano())/1e9 + float64(skew) + winEpoch
	t -= math.Mod(t, 300)
	t *= 1e9 / 100
	text := []byte(strconv.FormatFloat(t, 'f', 0, 64) + edgeTTSToken)
	digest := sha256.Sum256(append([]byte(edgeCopyright), text...))
	lo, hi := cs64(text, digest[:])
	var sum [8]byte
	binary.LittleEndian.PutUint32(sum[:4], lo)
	binary.LittleEndian.PutUint32(sum[4:], hi)
	return strings.ToUpper(hex.EncodeToString(sum[:]) + "-" + hex.EncodeToString(digest[:]))
}

// edgeCopyright is the line the token's hash starts with.
const edgeCopyright = "Copyright (C) Microsoft Corporation. All rights reserved."

// cs64Coefficients are the checksum's fixed starting terms: a multiplier and
// an offset each.
var cs64Coefficients = [14][2]uint32{
	{0xE82E91B1, 0xB32700D0}, {0x44DE24C6, 0x88DFF51D}, {0x3BEB65BC, 0x29514038},
	{0xC89C5933, 0xB328CBDF}, {0x8D1EC211, 0xD405B4D5}, {0x314EF5D5, 0x26E55F3C},
	{0xE92491B1, 0x607801C6}, {0xF0A5B9D5, 0x82B2C1FB}, {0x06064CF3, 0xFA51A3DA},
	{0xDA79FA60, 0x207CC464}, {0xBED20560, 0x3C3C74F3}, {0x89F9C9F8, 0xD2D14B61},
	{0x35FA38C6, 0xBB04A2C1}, {0xCB49E3C6, 0xC5626167},
}

func rol16(v uint32) uint32 { return v<<16 | v>>16 }

// cs64 is the token's checksum of text, keyed by the first eight bytes of
// digest. All arithmetic wraps at 32 bits.
func cs64(text, digest []byte) (uint32, uint32) {
	keyA := binary.LittleEndian.Uint32(digest[0:4]) | 1
	keyB := binary.LittleEndian.Uint32(digest[4:8]) | 1
	factors := [2]uint32{keyA * 0x82893933, keyB * 0x82893933}

	var terms, offsets []uint32
	for i, co := range cs64Coefficients {
		terms = append(terms, co[0]*factors[i%2])
		offsets = append(offsets, co[1])
	}
	// The text, after a zero byte, as little-endian words, padded with zeros
	// to an even number of words.
	data := append([]byte{0}, text...)
	for len(data)%4 != 0 {
		data = append(data, 0)
	}
	words := make([]uint32, 0, len(data)/4+1)
	for i := 0; i < len(data); i += 4 {
		words = append(words, binary.LittleEndian.Uint32(data[i:]))
	}
	if len(words)%2 == 1 {
		words = append(words, 0)
	}
	for i, w := range words {
		term, offset := w*keyA, rol16(w)*0xEF0569FB
		if i%2 == 1 {
			term, offset = w*keyB, rol16(w)*0xC31713DB
		}
		if i == 0 {
			term += 0xF2F90B1A * factors[0]
			offset += 0x0B1A0000
		}
		terms = append(terms, term)
		offsets = append(offsets, offset)
	}

	var swapAcc, swapLast, state, acc uint32
	for i := 0; i < len(terms); i += 2 {
		x, y := terms[i], terms[i+1]
		q := rol16(offsets[i]+x) * 0x76F50F34
		swapAcc += rol16(q)*0xC3EFEA97 + q
		q = rol16(offsets[i+1]+y) * 0x1881CE3C
		swapLast = rol16(q)*0x35BD1EC9 + q
		swapAcc += swapLast

		state = state*keyA + x
		state = rol16(state) * 0xCF98B111
		state = rol16(state) * 0x87085B9F
		state = rol16(state) * 0x12CEB96D
		state = rol16(state) * 0x257E1D83
		acc += state
		t := state*keyB + y
		t = rol16(t) * 0xA27416F5
		t = rol16(t) * 0xD38396FF
		state = rol16(rol16(t)*0x7C932B89) * 0xBFA49F69
		acc += state
	}
	return swapLast ^ state, swapAcc ^ acc
}

// edgeLongVoice is the full name the service wants for a voice:
// en-US-AriaNeural is "Microsoft Server Speech Text to Speech Voice (en-US,
// AriaNeural)".
func edgeLongVoice(short string) string {
	parts := strings.Split(short, "-")
	if len(parts) < 3 {
		return short
	}
	lang := parts[0] + "-" + parts[1]
	name := strings.Join(parts[2:], "-")
	return fmt.Sprintf("Microsoft Server Speech Text to Speech Voice (%s, %s)", lang, name)
}

// edgeSSML is the request for one piece of text.
func edgeSSML(voice string, rate int, text string) string {
	return "<speak version='1.0' xmlns='http://www.w3.org/2001/10/synthesis' xml:lang='en-US'>" +
		"<voice name='" + ssmlEscape(edgeLongVoice(voice)) + "'>" +
		fmt.Sprintf("<prosody pitch='+0Hz' rate='%+d%%' volume='+0%%'>", rate) +
		ssmlEscape(cleanSpeech(text)) +
		"</prosody></voice></speak>"
}

func ssmlEscape(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "'", "&apos;", "\"", "&quot;")
	return r.Replace(s)
}

// cleanSpeech drops the control characters the service refuses, keeping
// line breaks as spaces.
func cleanSpeech(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return ' '
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
			return -1
		}
		return r
	}, s)
}

// edgeTimestamp is the time as the service's own messages write it.
func edgeTimestamp(t time.Time) string {
	return t.UTC().Format("Mon Jan 02 2006 15:04:05") + " GMT+0000 (Coordinated Universal Time)"
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// speechPieces cuts text into pieces the service takes in one request,
// at sentence ends where it can.
func speechPieces(text string, max int) []string {
	var out []string
	cur := ""
	for _, s := range splitSentences(text) {
		for len([]rune(s)) > max {
			rs := []rune(s)
			cut := max
			for i := max; i > max/2; i-- {
				if rs[i] == ' ' {
					cut = i
					break
				}
			}
			if cur != "" {
				out = append(out, cur)
				cur = ""
			}
			out = append(out, strings.TrimSpace(string(rs[:cut])))
			s = strings.TrimSpace(string(rs[cut:]))
		}
		switch {
		case cur == "":
			cur = s
		case len([]rune(cur))+1+len([]rune(s)) <= max:
			cur += " " + s
		default:
			out = append(out, cur)
			cur = s
		}
	}
	if strings.TrimSpace(cur) != "" {
		out = append(out, cur)
	}
	return out
}

// bingSpeech caches the last voices made: the reader often plays a word
// again.
var bingSpeech = struct {
	mu    sync.Mutex
	order []string
	audio map[string][]byte
}{audio: map[string][]byte{}}

const bingSpeechCacheSize = 32

// bingSpeak has Bing's voice read text, and answers the MP3.
func (c *chatClient) bingSpeak(ctx context.Context, cfg *config.Config, text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("没有要朗读的文字")
	}
	voice, rate := cfg.Voice(), cfg.TTSRate
	key := fmt.Sprintf("%s|%d|%s", voice, rate, text)
	bingSpeech.mu.Lock()
	if b, ok := bingSpeech.audio[key]; ok {
		bingSpeech.mu.Unlock()
		return b, nil
	}
	bingSpeech.mu.Unlock()

	var all []byte
	for _, piece := range speechPieces(text, 1000) {
		b, err := c.edgeSynthesize(ctx, voice, rate, piece)
		if err != nil {
			return nil, err
		}
		all = append(all, b...)
	}

	bingSpeech.mu.Lock()
	if _, ok := bingSpeech.audio[key]; !ok {
		bingSpeech.order = append(bingSpeech.order, key)
		if len(bingSpeech.order) > bingSpeechCacheSize {
			delete(bingSpeech.audio, bingSpeech.order[0])
			bingSpeech.order = bingSpeech.order[1:]
		}
	}
	bingSpeech.audio[key] = all
	bingSpeech.mu.Unlock()
	return all, nil
}

// edgeSynthesize reads one piece. A refused connection may be a clock that is
// off: the server's clock is read, and the piece asked for once more.
func (c *chatClient) edgeSynthesize(ctx context.Context, voice string, rate int, text string) ([]byte, error) {
	b, err := c.edgeSynthesizeOnce(ctx, voice, rate, text)
	if err == nil || ctx.Err() != nil {
		return b, err
	}
	var hs *edgeHandshakeError
	if !errors.As(err, &hs) || !c.adjustEdgeClock(ctx) {
		return nil, err
	}
	return c.edgeSynthesizeOnce(ctx, voice, rate, text)
}

// edgeHandshakeError is the service turning the connection down.
type edgeHandshakeError struct{ err error }

func (e *edgeHandshakeError) Error() string {
	return "必应语音拒绝了连接，免费接口可能变了：" + e.err.Error()
}
func (e *edgeHandshakeError) Unwrap() error { return e.err }

// adjustEdgeClock sets the skew from the Date the server answers with,
// reporting whether it changed.
func (c *chatClient) adjustEdgeClock(ctx context.Context) bool {
	u, err := url.Parse(edgeTTSURL)
	if err != nil {
		return false
	}
	scheme := "https"
	if u.Scheme == "ws" {
		scheme = "http"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, scheme+"://"+u.Host+"/", nil)
	if err != nil {
		return false
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	server, err := http.ParseTime(resp.Header.Get("Date"))
	if err != nil {
		return false
	}
	skew := server.Unix() - time.Now().Unix()
	edgeClockSkew.mu.Lock()
	defer edgeClockSkew.mu.Unlock()
	if skew == edgeClockSkew.sec || (skew > -60 && skew < 60 && edgeClockSkew.sec == 0) {
		return false
	}
	edgeClockSkew.sec = skew
	return true
}

// wsFrame is one websocket message with its kind: text or binary.
type wsFrame struct {
	typ  byte
	data []byte
}

var frameCodec = websocket.Codec{
	Marshal: func(v interface{}) ([]byte, byte, error) {
		f := v.(wsFrame)
		return f.data, f.typ, nil
	},
	Unmarshal: func(data []byte, typ byte, v interface{}) error {
		f := v.(*wsFrame)
		f.typ, f.data = typ, append([]byte(nil), data...)
		return nil
	},
}

func (c *chatClient) edgeSynthesizeOnce(ctx context.Context, voice string, rate int, text string) ([]byte, error) {
	connID := randomHex(16)
	// The parameters go in the order Edge sends them.
	query := "TrustedClientToken=" + edgeTTSToken + "&ConnectionId=" + connID +
		"&Sec-MS-GEC=" + secMSGEC(time.Now()) + "&Sec-MS-GEC-Version=2-" + edgeChromium
	cfg, err := websocket.NewConfig(edgeTTSURL+"?"+query, edgeOrigin)
	if err != nil {
		return nil, err
	}
	major := strings.SplitN(edgeChromium, ".", 2)[0]
	cfg.Header = http.Header{
		"Pragma":          {"no-cache"},
		"Cache-Control":   {"no-cache"},
		"Accept-Encoding": {"gzip, deflate, br, zstd"},
		"Accept-Language": {"en-US,en;q=0.9"},
		"User-Agent": {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/" +
			major + ".0.0.0 Safari/537.36 Edg/" + major + ".0.0.0"},
		"Cookie": {"muid=" + strings.ToUpper(randomHex(16)) + ";"},
	}

	conn, err := c.dialFor(ctx, cfg.Location)
	if err != nil {
		return nil, fmt.Errorf("连不上必应语音：%w", err)
	}
	defer conn.Close()
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	} else {
		_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()

	ws, err := websocket.NewClient(cfg, conn)
	if err != nil {
		return nil, &edgeHandshakeError{err}
	}
	defer ws.Close()

	now := time.Now()
	speechConfig := "X-Timestamp:" + edgeTimestamp(now) + "\r\n" +
		"Content-Type:application/json; charset=utf-8\r\nPath:speech.config\r\n\r\n" +
		`{"context":{"synthesis":{"audio":{"metadataoptions":{"sentenceBoundaryEnabled":"false","wordBoundaryEnabled":"false"},"outputFormat":"` +
		edgeAudioFormat + `"}}}}` + "\r\n"
	if err := websocket.Message.Send(ws, speechConfig); err != nil {
		return nil, err
	}
	ssml := "X-RequestId:" + randomHex(16) + "\r\nContent-Type:application/ssml+xml\r\n" +
		"X-Timestamp:" + edgeTimestamp(now) + "Z\r\nPath:ssml\r\n\r\n" + edgeSSML(voice, rate, text)
	if err := websocket.Message.Send(ws, ssml); err != nil {
		return nil, err
	}

	var audio []byte
	for {
		var f wsFrame
		if err := frameCodec.Receive(ws, &f); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, fmt.Errorf("必应语音中断了：%w", err)
		}
		switch f.typ {
		case websocket.TextFrame:
			headers, _ := splitEdgeMessage(f.data)
			if headers["Path"] == "turn.end" {
				if len(audio) == 0 {
					return nil, errors.New("必应语音没有返回声音，可能是音色名不对")
				}
				return audio, nil
			}
		case websocket.BinaryFrame:
			data, ok := edgeAudioChunk(f.data)
			if ok {
				audio = append(audio, data...)
			}
		}
	}
}

// splitEdgeMessage parses a text message: header lines, an empty line, a body.
func splitEdgeMessage(msg []byte) (map[string]string, []byte) {
	head, body, _ := strings.Cut(string(msg), "\r\n\r\n")
	headers := map[string]string{}
	for _, line := range strings.Split(head, "\r\n") {
		if k, v, ok := strings.Cut(line, ":"); ok {
			headers[k] = strings.TrimSpace(v)
		}
	}
	return headers, []byte(body)
}

// edgeAudioChunk reads a binary message: two bytes giving the length of the
// headers, the headers, and the audio. It reports whether the message is
// audio.
func edgeAudioChunk(msg []byte) ([]byte, bool) {
	if len(msg) < 2 {
		return nil, false
	}
	n := int(binary.BigEndian.Uint16(msg[:2]))
	if 2+n > len(msg) {
		return nil, false
	}
	headers, _ := splitEdgeMessage(append(msg[2:2+n:2+n], "\r\n\r\n"...))
	if headers["Path"] != "audio" {
		return nil, false
	}
	return msg[2+n:], true
}

// dialFor opens the connection a websocket address needs, through the proxy
// the settings give: TLS for wss, plain for ws.
func (c *chatClient) dialFor(ctx context.Context, u *url.URL) (net.Conn, error) {
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "443"
		if u.Scheme == "ws" {
			port = "80"
		}
	}
	addr := net.JoinHostPort(host, port)
	raw, err := c.dialTCP(ctx, addr)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "wss" {
		return raw, nil
	}
	tc := tls.Client(raw, &tls.Config{ServerName: host})
	if err := tc.HandshakeContext(ctx); err != nil {
		raw.Close()
		return nil, err
	}
	return tc, nil
}

// dialTCP reaches addr the way the HTTP client would: through its SOCKS5
// dialer, through an HTTP proxy with CONNECT, or directly.
func (c *chatClient) dialTCP(ctx context.Context, addr string) (net.Conn, error) {
	var t *http.Transport
	if c != nil && c.http != nil {
		t, _ = c.http.Transport.(*http.Transport)
	}
	if t != nil && t.DialContext != nil && t.Proxy == nil {
		return t.DialContext(ctx, "tcp", addr)
	}
	if t != nil && t.Proxy != nil {
		req := &http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "https", Host: addr}, Header: http.Header{}}
		if pu, err := t.Proxy(req); err == nil && pu != nil {
			return dialConnect(ctx, pu, addr)
		}
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// dialConnect opens a tunnel to addr through an HTTP proxy.
func dialConnect(ctx context.Context, proxy *url.URL, addr string) (net.Conn, error) {
	paddr := proxy.Host
	if proxy.Port() == "" {
		paddr = net.JoinHostPort(proxy.Hostname(), "80")
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", paddr)
	if err != nil {
		return nil, err
	}
	req := "CONNECT " + addr + " HTTP/1.1\r\nHost: " + addr + "\r\n"
	if proxy.User != nil {
		pass, _ := proxy.User.Password()
		auth := base64.StdEncoding.EncodeToString([]byte(proxy.User.Username() + ":" + pass))
		req += "Proxy-Authorization: Basic " + auth + "\r\n"
	}
	req += "\r\n"
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodConnect})
	if err != nil {
		conn.Close()
		return nil, err
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, fmt.Errorf("代理拒绝了连接：%s", resp.Status)
	}
	_ = conn.SetDeadline(time.Time{})
	if br.Buffered() > 0 {
		conn.Close()
		return nil, errors.New("代理多发了数据")
	}
	return conn, nil
}
