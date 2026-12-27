package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"transreader-go/internal/config"
)

// The translation engines besides the model. DeepL takes the reader's keys;
// Google and Bing are reached with no key, through the endpoints Google's
// translation widgets and Bing's translator page call. Neither is an official
// API: either may slow a busy reader down, or change.

// machineTranslate translates the sentences into simplified Chinese with an
// engine, one translation per sentence, in order. contextText is the whole
// passage, which DeepL reads for context; the others translate the sentences
// as they are.
func (c *chatClient) machineTranslate(ctx context.Context, cfg *config.Config, engine string, sources []string, contextText string) ([]string, error) {
	switch engine {
	case config.EngineDeepL:
		return c.deeplTranslate(ctx, cfg.DeepLKeys, sources, contextText)
	case config.EngineGoogle:
		return c.googleTranslate(ctx, sources)
	case config.EngineBing:
		return c.bingTranslate(ctx, sources)
	}
	return nil, fmt.Errorf("不认识的翻译引擎 %q", engine)
}

// browserUA is the user agent the keyless endpoints are asked with: the
// browsers they serve send one, and some refuse a request without. It is
// Chrome's, not Edge's: Bing's translator turns away a page request that says
// it is Edge (403). Edge's voice service sends its own, in tts_bing.go.
const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"

// setBrowserHeaders makes a request look like the browser's own, which the
// keyless endpoints are friendlier to.
func setBrowserHeaders(req *http.Request) {
	req.Header.Set("User-Agent", browserUA)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,zh-CN;q=0.8")
}

// errRateLimited is an endpoint turning the reader's network away for asking
// too often, which another endpoint may not do.
var errRateLimited = errors.New("rate limited")

// logEngineFailure writes what an endpoint answered to the log, so a failure
// the reader sees can be traced.
func logEngineFailure(what string, status int, final string, body []byte) {
	log.Printf("engine: %s answered %d at %s: %s", what, status, final, truncate(strings.TrimSpace(string(body)), 300))
}

// engineHTTPError is an engine answering with an error status.
type engineHTTPError struct {
	Engine string
	Status int
	Body   string
}

func (e *engineHTTPError) Error() string {
	switch {
	case e.Status == http.StatusTooManyRequests:
		return e.Engine + "翻译请求太频繁，被暂时限制了；稍后重试，或换一个引擎"
	case e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden:
		return fmt.Sprintf("%s翻译拒绝了请求（%d），免费接口可能变了", e.Engine, e.Status)
	case e.Status >= 500:
		return e.Engine + "翻译服务暂时出错"
	}
	msg := fmt.Sprintf("%s翻译返回 %d", e.Engine, e.Status)
	if b := strings.TrimSpace(e.Body); b != "" {
		msg += "：" + truncate(b, 160)
	}
	return msg
}

// batches cuts the sentences into runs of at most maxItems sentences and
// about maxRunes characters, so one request stays small. A sentence longer
// than maxRunes is a run of its own.
func batches(sources []string, maxItems, maxRunes int) [][2]int {
	var out [][2]int
	start, runes := 0, 0
	for i, s := range sources {
		n := len([]rune(s))
		if i > start && (i-start >= maxItems || runes+n > maxRunes) {
			out = append(out, [2]int{start, i})
			start, runes = i, 0
		}
		runes += n
	}
	if start < len(sources) {
		out = append(out, [2]int{start, len(sources)})
	}
	return out
}

// ─── Google ───

// googleEndpoint is one keyless way into Google Translate. Google turns busy
// networks away from some of them (an answer of 429, or a redirect to its
// "unusual traffic" page) while others still answer, so they are tried in
// turn, and the one that answered last is tried first next time.
type googleEndpoint struct {
	name string
	url  string
	// multi sends each sentence as a q of its own and gets one translation
	// each; otherwise the sentences go as one text, a sentence a line.
	multi bool
}

var googleEndpoints = []googleEndpoint{
	{"single?client=at", "https://translate.googleapis.com/translate_a/single?client=at&dt=t", false},
	{"t?client=dict-chrome-ex", "https://clients5.google.com/translate_a/t?client=dict-chrome-ex", true},
	{"single?client=gtx", "https://translate.googleapis.com/translate_a/single?client=gtx&dt=t", false},
}

var googleLast struct {
	mu  sync.Mutex
	idx int
}

// googleTranslate translates the sentences with Google, a batch at a time.
func (c *chatClient) googleTranslate(ctx context.Context, sources []string) ([]string, error) {
	out := make([]string, len(sources))
	for _, b := range batches(sources, 40, 1500) {
		zh, err := c.googleTranslateBatch(ctx, sources[b[0]:b[1]])
		if err != nil {
			return nil, err
		}
		copy(out[b[0]:], zh)
	}
	return out, nil
}

// googleTranslateBatch tries the endpoints, starting with the one that
// answered last, until one translates the batch.
func (c *chatClient) googleTranslateBatch(ctx context.Context, part []string) ([]string, error) {
	googleLast.mu.Lock()
	start := googleLast.idx
	googleLast.mu.Unlock()
	var firstErr error
	limited := 0
	for k := range googleEndpoints {
		i := (start + k) % len(googleEndpoints)
		zh, err := c.googleTranslateWith(ctx, googleEndpoints[i], part)
		if err == nil {
			googleLast.mu.Lock()
			googleLast.idx = i
			googleLast.mu.Unlock()
			return zh, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, errRateLimited) {
			limited++
		} else if firstErr == nil {
			firstErr = err
		}
	}
	if limited == len(googleEndpoints) {
		return nil, errors.New("谷歌把你现在的网络暂时限流了（共用的代理或 VPN 出口常这样）；换个节点、稍后重试，或者换必应")
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return nil, errors.New("谷歌翻译暂时用不了，稍后重试，或换一个引擎")
}

// googleTranslateWith translates a batch through one endpoint. A batch sent as
// lines whose lines do not come back one for one is asked for a sentence at a
// time.
func (c *chatClient) googleTranslateWith(ctx context.Context, ep googleEndpoint, part []string) ([]string, error) {
	if ep.multi {
		zh, err := c.googleGet(ctx, ep, part)
		if err != nil {
			return nil, err
		}
		if len(zh) != len(part) {
			return nil, fmt.Errorf("谷歌返回了 %d 段译文，应为 %d 段", len(zh), len(part))
		}
		return zh, nil
	}
	zh, err := c.googleGet(ctx, ep, []string{strings.Join(part, "\n")})
	if err != nil {
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(zh[0], "\n"), "\n")
	if len(lines) == len(part) {
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		return lines, nil
	}
	out := make([]string, len(part))
	for i, s := range part {
		one, err := c.googleGet(ctx, ep, []string{s})
		if err != nil {
			return nil, err
		}
		out[i] = strings.TrimSpace(strings.ReplaceAll(one[0], "\n", " "))
	}
	return out, nil
}

// googleGet is one request, answering a translation for each text.
func (c *chatClient) googleGet(ctx context.Context, ep googleEndpoint, texts []string) ([]string, error) {
	q := url.Values{}
	q.Set("sl", "auto")
	q.Set("tl", "zh-CN")
	for _, t := range texts {
		q.Add("q", t)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ep.url+"&"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(req)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上谷歌翻译：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	final := ep.name
	if resp.Request != nil && resp.Request.URL != nil {
		final = resp.Request.URL.Host + resp.Request.URL.Path
	}
	if resp.StatusCode != http.StatusOK {
		logEngineFailure("google "+ep.name, resp.StatusCode, final, data)
		if resp.StatusCode == http.StatusTooManyRequests || strings.Contains(final, "/sorry") {
			return nil, errRateLimited
		}
		return nil, &engineHTTPError{Engine: "谷歌", Status: resp.StatusCode}
	}
	var zh []string
	if ep.multi {
		zh, err = parseGoogleList(data)
	} else {
		var one string
		one, err = parseGoogleTranslation(data)
		zh = []string{one}
	}
	if err != nil {
		logEngineFailure("google "+ep.name, resp.StatusCode, final, data)
		if strings.Contains(final, "/sorry") || bytes.HasPrefix(bytes.TrimSpace(data), []byte("<")) {
			return nil, errRateLimited
		}
		return nil, errors.New("谷歌翻译的回应读不懂")
	}
	return zh, nil
}

// parseGoogleTranslation reads the translation out of the single endpoint's
// answer: an array whose first item lists the translated segments, each an
// array with the translation first.
func parseGoogleTranslation(data []byte) (string, error) {
	var top []json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || len(top) == 0 {
		return "", errors.New("not an array")
	}
	var segs [][]json.RawMessage
	if err := json.Unmarshal(top[0], &segs); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, seg := range segs {
		if len(seg) == 0 {
			continue
		}
		var s string
		if json.Unmarshal(seg[0], &s) == nil {
			b.WriteString(s)
		}
	}
	if b.Len() == 0 {
		return "", errors.New("no translation")
	}
	return b.String(), nil
}

// parseGoogleList reads the t endpoint's answer: one item per text, each the
// translation, or the translation and the language it was taken to be in.
func parseGoogleList(data []byte) ([]string, error) {
	var top []json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil || len(top) == 0 {
		return nil, errors.New("not an array")
	}
	out := make([]string, 0, len(top))
	for _, item := range top {
		var s string
		if json.Unmarshal(item, &s) == nil {
			out = append(out, s)
			continue
		}
		var pair []json.RawMessage
		if json.Unmarshal(item, &pair) != nil || len(pair) == 0 || json.Unmarshal(pair[0], &s) != nil {
			return nil, errors.New("unexpected item")
		}
		out = append(out, s)
	}
	return out, nil
}

// ─── Bing ───

// Bing is reached the way its translator page reaches it: the page hands out
// a session (cookies, and the IG, IID, key and token values written into it),
// and the page's translate requests send them back. From China, www.bing.com
// sends the reader on to cn.bing.com, which answers the same way; the session
// keeps whichever host the page came from.
var bingTranslatorURL = "https://www.bing.com/translator"

type bingSession struct {
	host       string // scheme and host the page came from, as https://cn.bing.com
	ig, iid    string
	key, token string
	client     *http.Client // carries the page's cookies
	at         time.Time
	ttl        time.Duration
}

var bingSess struct {
	mu sync.Mutex
	s  *bingSession
}

var (
	bingIGRe = regexp.MustCompile(`IG:"([^"]+)"`)
	// The translator box's own IID, as translator.5028: the page has other
	// elements with an IID of their own.
	bingIIDRe   = regexp.MustCompile(`data-iid="(translator\.\d+)"`)
	bingAbuseRe = regexp.MustCompile(`params_AbusePreventionHelper\s*=\s*\[\s*(\d+)\s*,\s*"([^"]+)"\s*,\s*(\d+)`)
)

// bingSessionFor is the session to translate with: the one kept while it
// lasts, else a new one from the translator page.
func (c *chatClient) bingSessionFor(ctx context.Context, fresh bool) (*bingSession, error) {
	bingSess.mu.Lock()
	defer bingSess.mu.Unlock()
	if s := bingSess.s; !fresh && s != nil && time.Since(s.at) < s.ttl {
		return s, nil
	}
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Transport: c.http.Transport, Jar: jar}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bingTranslatorURL, nil)
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(req)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上必应翻译：%w", err)
	}
	defer resp.Body.Close()
	page, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		logEngineFailure("bing translator page", resp.StatusCode, resp.Request.URL.String(), page)
		return nil, fmt.Errorf("打开 %s 的翻译页时：%w", resp.Request.URL.Host, &engineHTTPError{Engine: "必应", Status: resp.StatusCode})
	}
	ig := bingIGRe.FindSubmatch(page)
	abuse := bingAbuseRe.FindSubmatch(page)
	if ig == nil || abuse == nil {
		logEngineFailure("bing translator page (no session values)", resp.StatusCode, resp.Request.URL.String(), page)
		return nil, errors.New("必应翻译的页面变了，读不到会话参数")
	}
	iid := "translator.5028"
	if m := bingIIDRe.FindSubmatch(page); m != nil {
		iid = string(m[1])
	}
	ttl := 30 * time.Minute
	if ms, err := strconv.ParseInt(string(abuse[3]), 10, 64); err == nil && ms > 0 {
		// A little before Bing's own expiry.
		ttl = time.Duration(ms)*time.Millisecond - time.Minute
		if ttl < time.Minute {
			ttl = time.Minute
		}
	}
	u := resp.Request.URL
	s := &bingSession{
		host: u.Scheme + "://" + u.Host, ig: string(ig[1]), iid: iid,
		key: string(abuse[1]), token: string(abuse[2]),
		client: client, at: time.Now(), ttl: ttl,
	}
	bingSess.s = s
	return s, nil
}

// bingTranslate translates the sentences with Bing. A batch of sentences goes
// as one text, a sentence a line; when the lines that come back do not match,
// each sentence of the batch is asked for alone.
func (c *chatClient) bingTranslate(ctx context.Context, sources []string) ([]string, error) {
	out := make([]string, len(sources))
	// The page takes 1000 characters a request.
	for _, b := range batches(sources, 30, 900) {
		part := sources[b[0]:b[1]]
		zh, err := c.bingTranslateText(ctx, strings.Join(part, "\n"))
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimRight(zh, "\n"), "\n")
		if len(lines) == len(part) {
			for i, l := range lines {
				out[b[0]+i] = strings.TrimSpace(l)
			}
			continue
		}
		for i, s := range part {
			one, err := c.bingTranslateText(ctx, s)
			if err != nil {
				return nil, err
			}
			out[b[0]+i] = strings.TrimSpace(strings.ReplaceAll(one, "\n", " "))
		}
	}
	return out, nil
}

// bingTranslateText is one translation request, made again once with a new
// session when Bing turns the kept one down.
func (c *chatClient) bingTranslateText(ctx context.Context, text string) (string, error) {
	for attempt := 0; ; attempt++ {
		s, err := c.bingSessionFor(ctx, attempt > 0)
		if err != nil {
			return "", err
		}
		zh, stale, err := c.bingTranslateWith(ctx, s, text)
		if err == nil {
			return zh, nil
		}
		if !stale || attempt > 0 || ctx.Err() != nil {
			return "", err
		}
	}
}

// bingTranslateWith is one request with a session. It reports whether the
// session was turned down, so a new one may do.
func (c *chatClient) bingTranslateWith(ctx context.Context, s *bingSession, text string) (string, bool, error) {
	form := url.Values{}
	form.Set("fromLang", "auto-detect")
	form.Set("to", "zh-Hans")
	form.Set("text", text)
	form.Set("token", s.token)
	form.Set("key", s.key)
	endpoint := s.host + "/ttranslatev3?isVertical=1&IG=" + url.QueryEscape(s.ig) + "&IID=" + url.QueryEscape(s.iid)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", false, err
	}
	setBrowserHeaders(req)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", s.host+"/translator")
	resp, err := s.client.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("连不上必应翻译：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		logEngineFailure("bing ttranslatev3", resp.StatusCode, endpoint, data)
		stale := resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == 205
		host := strings.TrimPrefix(s.host, "https://")
		return "", stale, fmt.Errorf("向 %s 发翻译请求时：%w", host, &engineHTTPError{Engine: "必应", Status: resp.StatusCode})
	}
	var parsed []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil || len(parsed) == 0 || len(parsed[0].Translations) == 0 {
		logEngineFailure("bing ttranslatev3", resp.StatusCode, endpoint, data)
		// An error comes back as an object, as {"statusCode":205} for a session
		// that ran out, or a captcha for a network Bing doubts.
		var obj struct {
			StatusCode  int  `json:"statusCode"`
			ShowCaptcha bool `json:"ShowCaptcha"`
		}
		if json.Unmarshal(data, &obj) == nil {
			if obj.ShowCaptcha {
				return "", false, errors.New("必应要求人机验证，这个网络暂时用不了必应翻译；稍后重试，或换一个引擎")
			}
			if obj.StatusCode != 0 {
				return "", true, &engineHTTPError{Engine: "必应", Status: obj.StatusCode}
			}
		}
		return "", true, errors.New("必应翻译的回应读不懂")
	}
	return parsed[0].Translations[0].Text, false, nil
}
