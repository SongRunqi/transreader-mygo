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
	"net/url"
	"strings"
	"sync"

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

// Bing's engine is reached the way Microsoft Edge's built-in translator
// reaches it: one POST of the sentences as a JSON list, answered with a
// translation for each, with no key, token or session. Bing's own translator
// page (www.bing.com/ttranslatev3) now turns away anything but a browser, and
// Edge's old token endpoint (edge.microsoft.com/translate/auth) is gone.
var bingTranslateURL = "https://edge.microsoft.com/translate/translatetext"

// bingTranslate translates the sentences with Bing, a batch at a time.
func (c *chatClient) bingTranslate(ctx context.Context, sources []string) ([]string, error) {
	out := make([]string, len(sources))
	for _, b := range batches(sources, 50, 5000) {
		zh, err := c.bingTranslateBatch(ctx, sources[b[0]:b[1]])
		if err != nil {
			return nil, err
		}
		copy(out[b[0]:], zh)
	}
	return out, nil
}

// bingTranslateBatch is one request: each sentence goes as an item of its
// own, and comes back as an item of its own.
func (c *chatClient) bingTranslateBatch(ctx context.Context, part []string) ([]string, error) {
	body, err := json.Marshal(part)
	if err != nil {
		return nil, err
	}
	endpoint := bingTranslateURL + "?from=&to=zh-Hans&isEnterpriseClient=false"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	setBrowserHeaders(req)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上必应翻译：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		logEngineFailure("bing translatetext", resp.StatusCode, endpoint, data)
		return nil, &engineHTTPError{Engine: "必应", Status: resp.StatusCode}
	}
	var parsed []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil || len(parsed) != len(part) {
		logEngineFailure("bing translatetext", resp.StatusCode, endpoint, data)
		return nil, errors.New("必应翻译的回应读不懂")
	}
	out := make([]string, len(part))
	for i, p := range parsed {
		if len(p.Translations) == 0 {
			logEngineFailure("bing translatetext", resp.StatusCode, endpoint, data)
			return nil, errors.New("必应翻译的回应读不懂")
		}
		out[i] = strings.TrimSpace(p.Translations[0].Text)
	}
	return out, nil
}
