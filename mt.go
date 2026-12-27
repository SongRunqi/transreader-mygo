package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"transreader-go/internal/config"
)

// The translation engines besides the model. DeepL takes the reader's keys;
// Google and Bing are reached with no key, through the endpoints Google's
// translation widget and Microsoft Edge's built-in translator call. Neither is
// an official API: either may slow a busy reader down, or change.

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
// browsers they serve send one, and some refuse a request without.
const browserUA = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36 Edg/143.0.0.0"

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

// googleTranslateURL is the keyless endpoint of Google's translation widget;
// tests point it at a fake.
var googleTranslateURL = "https://translate.googleapis.com/translate_a/single"

// googleTranslate translates the sentences with Google. A batch of sentences
// goes as one text, a sentence a line; when the lines that come back do not
// match, each sentence of the batch is asked for alone.
func (c *chatClient) googleTranslate(ctx context.Context, sources []string) ([]string, error) {
	out := make([]string, len(sources))
	for _, b := range batches(sources, 40, 1500) {
		part := sources[b[0]:b[1]]
		zh, err := c.googleTranslateText(ctx, strings.Join(part, "\n"))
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
			zh, err := c.googleTranslateText(ctx, s)
			if err != nil {
				return nil, err
			}
			out[b[0]+i] = strings.TrimSpace(strings.ReplaceAll(zh, "\n", " "))
		}
	}
	return out, nil
}

// googleTranslateText is one request: text in any language to simplified
// Chinese.
func (c *chatClient) googleTranslateText(ctx context.Context, text string) (string, error) {
	q := url.Values{}
	q.Set("client", "gtx")
	q.Set("sl", "auto")
	q.Set("tl", "zh-CN")
	q.Set("dt", "t")
	q.Set("q", text)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, googleTranslateURL+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", browserUA)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("连不上谷歌翻译：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return "", &engineHTTPError{Engine: "谷歌", Status: resp.StatusCode, Body: string(data)}
	}
	zh, err := parseGoogleTranslation(data)
	if err != nil {
		// Google answers a client it takes for a robot with a page, not JSON.
		return "", errors.New("谷歌翻译的回应读不懂，可能被暂时限制了；稍后重试，或换一个引擎")
	}
	return zh, nil
}

// parseGoogleTranslation reads the translation out of the widget's answer:
// an array whose first item lists the translated segments, each an array
// with the translation first.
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

// ─── Bing ───

// The endpoints of Microsoft Edge's built-in translator: one hands out a
// short-lived token, the other is Microsoft Translator's API, which takes it.
// Tests point them at a fake.
var (
	bingAuthURL      = "https://edge.microsoft.com/translate/auth"
	bingTranslateURL = "https://api-edge.cognitive.microsofttranslator.com/translate"
)

// bingToken keeps the token between translations: it lasts about ten minutes,
// and is fetched again a little before that, or when Bing turns it down.
var bingToken struct {
	mu  sync.Mutex
	val string
	at  time.Time
}

const bingTokenTTL = 8 * time.Minute

func (c *chatClient) bingAuth(ctx context.Context, fresh bool) (string, error) {
	bingToken.mu.Lock()
	defer bingToken.mu.Unlock()
	if !fresh && bingToken.val != "" && time.Since(bingToken.at) < bingTokenTTL {
		return bingToken.val, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, bingAuthURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", browserUA)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("连不上必应翻译：%w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	tok := strings.TrimSpace(string(data))
	if resp.StatusCode != http.StatusOK || tok == "" || strings.ContainsAny(tok, " <{") {
		return "", &engineHTTPError{Engine: "必应", Status: resp.StatusCode}
	}
	bingToken.val, bingToken.at = tok, time.Now()
	return tok, nil
}

// bingTranslate translates the sentences with Bing, which takes them as a
// list and answers one translation each.
func (c *chatClient) bingTranslate(ctx context.Context, sources []string) ([]string, error) {
	out := make([]string, 0, len(sources))
	for _, b := range batches(sources, 100, 5000) {
		zh, err := c.bingTranslateBatch(ctx, sources[b[0]:b[1]])
		if err != nil {
			return nil, err
		}
		out = append(out, zh...)
	}
	return out, nil
}

func (c *chatClient) bingTranslateBatch(ctx context.Context, texts []string) ([]string, error) {
	type item struct {
		Text string `json:"Text"`
	}
	items := make([]item, len(texts))
	for i, t := range texts {
		items[i] = item{t}
	}
	body, err := json.Marshal(items)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		tok, err := c.bingAuth(ctx, attempt > 0)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			bingTranslateURL+"?from=&to=zh-Hans&api-version=3.0", bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", browserUA)
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, fmt.Errorf("连不上必应翻译：%w", err)
		}
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		resp.Body.Close()
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 {
			continue // the token ran out early: one more try with a new one
		}
		if resp.StatusCode != http.StatusOK {
			return nil, &engineHTTPError{Engine: "必应", Status: resp.StatusCode, Body: bingErrorMessage(data)}
		}
		var parsed []struct {
			Translations []struct {
				Text string `json:"text"`
			} `json:"translations"`
		}
		if err := json.Unmarshal(data, &parsed); err != nil {
			return nil, fmt.Errorf("必应翻译的回应读不懂：%w", err)
		}
		if len(parsed) != len(texts) {
			return nil, fmt.Errorf("必应返回了 %d 段译文，应为 %d 段", len(parsed), len(texts))
		}
		out := make([]string, len(parsed))
		for i, p := range parsed {
			if len(p.Translations) > 0 {
				out[i] = p.Translations[0].Text
			}
		}
		return out, nil
	}
}

// bingErrorMessage is the message in a Microsoft Translator error.
func bingErrorMessage(data []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return string(data)
}
