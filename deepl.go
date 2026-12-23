package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"transreader-go/internal/config"
)

// DeepL's API answers at one host for Free keys and another for Pro keys;
// a Free key ends in ":fx".
const (
	deeplFreeHost = "https://api-free.deepl.com"
	deeplProHost  = "https://api.deepl.com"
	// deeplTarget is simplified Chinese.
	deeplTarget = "ZH-HANS"
	// deeplNoLimit is what /v2/usage reports as the limit of a Pro account
	// with no cost control set: no limit at all.
	deeplNoLimit = int64(1_000_000_000_000)
)

// deeplHostOverride sends every key to one host, for tests.
var deeplHostOverride string

// deeplHostFor is the API host a key belongs to.
func deeplHostFor(key string) string {
	if deeplHostOverride != "" {
		return deeplHostOverride
	}
	if strings.HasSuffix(strings.TrimSpace(key), ":fx") {
		return deeplFreeHost
	}
	return deeplProHost
}

// deeplIsFree reports whether a key is a DeepL API Free key.
func deeplIsFree(key string) bool { return strings.HasSuffix(strings.TrimSpace(key), ":fx") }

// maskKey shows enough of a key to tell it from the others, and no more.
func maskKey(key string) string {
	k := strings.TrimSuffix(strings.TrimSpace(key), ":fx")
	if len(k) <= 4 {
		return "••••"
	}
	return "••••" + k[len(k)-4:]
}

// deeplKeyState is what is known of one key: its usage this billing period,
// and whether DeepL last turned it away.
type deeplKeyState struct {
	Count     int64
	Limit     int64
	Unlimited bool
	Known     bool // the usage has been read, or counted from a translation
	Exhausted bool // DeepL answered 456: the quota is used up
	Invalid   bool // DeepL answered 403: the key is wrong or revoked
	Err       string
	At        time.Time // when the usage was last read from DeepL
}

// remaining is how many characters the key has left, or -1 when there is no
// limit or it is not known yet.
func (s deeplKeyState) remaining() int64 {
	if !s.Known || s.Unlimited || s.Limit <= 0 {
		return -1
	}
	if r := s.Limit - s.Count; r > 0 {
		return r
	}
	return 0
}

// deeplKeyView is one key's state as the window shows it.
type deeplKeyView struct {
	Key  string // the key itself, which only the settings page uses to find it
	Mask string
	Free bool
	deeplKeyState
}

// deeplPool keeps the state of every DeepL key the app has used, shared by
// the window and the command line.
type deeplPool struct {
	mu       sync.Mutex
	states   map[string]*deeplKeyState
	fetching bool
	// onChange is called after a state changes, to redraw the window.
	onChange func()
}

var deeplKeys = &deeplPool{states: map[string]*deeplKeyState{}}

func (p *deeplPool) state(key string) *deeplKeyState {
	st := p.states[key]
	if st == nil {
		st = &deeplKeyState{}
		p.states[key] = st
	}
	return st
}

func (p *deeplPool) changed() {
	p.mu.Lock()
	fn := p.onChange
	p.mu.Unlock()
	if fn != nil {
		fn()
	}
}

// views is the state of keys, in their order.
func (p *deeplPool) views(keys []string) []deeplKeyView {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]deeplKeyView, 0, len(keys))
	for _, k := range keys {
		v := deeplKeyView{Key: k, Mask: maskKey(k), Free: deeplIsFree(k)}
		if st := p.states[k]; st != nil {
			v.deeplKeyState = *st
		}
		out = append(out, v)
	}
	return out
}

// order is the keys in the order to try them: those that should have the
// characters first, in the reader's order; then those DeepL last said were
// used up, as a new billing period may have begun; the invalid ones last.
func (p *deeplPool) order(keys []string, chars int64) []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	rank := func(k string) int {
		st := p.states[k]
		switch {
		case st == nil:
			return 0
		case st.Invalid:
			return 3
		case st.Exhausted:
			return 2
		case st.remaining() >= 0 && st.remaining() < chars:
			return 1
		}
		return 0
	}
	out := append([]string(nil), keys...)
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}

// summary is one line on the keys' usage for the main window: what is left,
// or what was used where there is no limit.
func deeplSummary(views []deeplKeyView) (text string, low bool) {
	if len(views) == 0 {
		return "", false
	}
	var left, used int64
	known, unlimited, usable := false, false, 0
	for _, v := range views {
		if v.Invalid {
			continue
		}
		if !v.Exhausted {
			usable++
		}
		if !v.Known {
			continue
		}
		known = true
		used += v.Count
		if v.Unlimited {
			unlimited = true
		} else if !v.Exhausted {
			left += v.remaining()
		}
	}
	switch {
	case usable == 0:
		return "DeepL 额度已用完", true
	case !known:
		return "DeepL 用量读取中", false
	case unlimited:
		return "DeepL 本期已用 " + formatChars(used), false
	}
	return "DeepL 剩余 " + formatChars(left), left < 20_000
}

// formatChars writes a count of characters the way a Chinese reader reads
// it: 3,200 字符, 38.2 万字符.
func formatChars(n int64) string {
	switch {
	case n >= 100_000_000:
		return trimZero(fmt.Sprintf("%.2f", float64(n)/100_000_000)) + " 亿字符"
	case n >= 10_000:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/10_000)) + " 万字符"
	}
	return groupDigits(n) + " 字符"
}

func trimZero(s string) string {
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

func groupDigits(n int64) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return s
	}
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// deeplError is DeepL turning a request down.
type deeplError struct {
	Status int
	Msg    string
}

func (e *deeplError) Error() string { return e.Msg }

// errDeepLNoKey is a DeepL translation with no key to make it with.
var errDeepLNoKey = errors.New("还没填 DeepL API Key：在设置的「翻译引擎」里添加")

type deeplTranslateRequest struct {
	Text                 []string `json:"text"`
	TargetLang           string   `json:"target_lang"`
	Context              string   `json:"context,omitempty"`
	ShowBilledCharacters bool     `json:"show_billed_characters"`
	// TagHandling and IgnoreTags keep the names protectNames wrapped
	// untranslated.
	TagHandling string   `json:"tag_handling,omitempty"`
	IgnoreTags  []string `json:"ignore_tags,omitempty"`
}

type deeplTranslateResponse struct {
	Translations []struct {
		Text             string `json:"text"`
		BilledCharacters int64  `json:"billed_characters"`
	} `json:"translations"`
}

// deeplTranslate translates texts with the first key that can. A key whose
// quota is used up (456) or that DeepL refuses (403) hands over to the
// next; when none is left the translation fails. context helps DeepL with
// the sentences and is not billed.
func (c *chatClient) deeplTranslate(ctx context.Context, keys []string, texts []string, contextText string) ([]string, error) {
	keys = config.CleanKeys(keys)
	if len(keys) == 0 {
		return nil, errDeepLNoKey
	}
	var chars int64
	for _, t := range texts {
		chars += int64(len([]rune(t)))
	}
	req := deeplTranslateRequest{
		Text:                 texts,
		TargetLang:           deeplTarget,
		Context:              contextText,
		ShowBilledCharacters: true,
	}
	// Product and people's names stay as written: with any in the text, the
	// whole request goes as XML with the names in a tag DeepL ignores.
	protected := make([]string, len(texts))
	anyName := false
	for i, t := range texts {
		var found bool
		protected[i], found = protectNames(t)
		anyName = anyName || found
	}
	if anyName {
		req.Text, req.TagHandling, req.IgnoreTags = protected, "xml", []string{keepTag}
	}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	var refused []string
	busy := false
	for _, key := range deeplKeys.order(keys, chars) {
		out, billed, err := c.deeplTranslateWith(ctx, key, body)
		if err == nil {
			if len(out) != len(texts) {
				return nil, fmt.Errorf("DeepL 返回了 %d 段译文，应为 %d 段", len(out), len(texts))
			}
			if anyName {
				for i := range out {
					out[i] = unprotectNames(out[i])
				}
			}
			deeplKeys.mu.Lock()
			st := deeplKeys.state(key)
			st.Exhausted, st.Invalid, st.Err = false, false, ""
			if st.Known {
				st.Count += billed
			}
			deeplKeys.mu.Unlock()
			deeplKeys.changed()
			return out, nil
		}
		var de *deeplError
		if !errors.As(err, &de) {
			// The network, not the key: the next key would fare no better.
			return nil, err
		}
		deeplKeys.mu.Lock()
		st := deeplKeys.state(key)
		switch {
		case de.Status == 456:
			st.Exhausted = true
			if st.Known && st.Limit > 0 && st.Count < st.Limit && !st.Unlimited {
				st.Count = st.Limit
			}
			refused = append(refused, maskKey(key)+" 额度用完")
		case de.Status == http.StatusForbidden || de.Status == http.StatusUnauthorized:
			st.Invalid = true
			refused = append(refused, maskKey(key)+" 无效")
		case de.Status == http.StatusTooManyRequests || de.Status == 529 || de.Status >= 500:
			busy = true
			refused = append(refused, maskKey(key)+" 繁忙")
		default:
			// The request itself: another key would get the same answer.
			deeplKeys.mu.Unlock()
			deeplKeys.changed()
			return nil, err
		}
		st.Err = de.Msg
		deeplKeys.mu.Unlock()
		deeplKeys.changed()
	}
	if busy {
		return nil, fmt.Errorf("DeepL 暂时繁忙，稍后点「重试」（%s）", strings.Join(refused, "，"))
	}
	if len(keys) == 1 {
		return nil, fmt.Errorf("DeepL Key %s", refused[0])
	}
	return nil, fmt.Errorf("所有 DeepL Key 都用不了：%s", strings.Join(refused, "，"))
}

// deeplTranslateWith is one translation request with one key.
func (c *chatClient) deeplTranslateWith(ctx context.Context, key string, body []byte) ([]string, int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, deeplHostFor(key)+"/v2/translate", bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "DeepL-Auth-Key "+strings.TrimSpace(key))
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, 0, &deeplError{Status: resp.StatusCode, Msg: deeplErrorMessage(resp.StatusCode, data)}
	}
	var out deeplTranslateResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, 0, fmt.Errorf("DeepL 的回应读不懂：%w", err)
	}
	texts := make([]string, len(out.Translations))
	var billed int64
	for i, t := range out.Translations {
		texts[i] = t.Text
		billed += t.BilledCharacters
	}
	return texts, billed, nil
}

// deeplErrorMessage says what a DeepL error status means, in the reader's
// words, with DeepL's own message where it gave one.
func deeplErrorMessage(status int, body []byte) string {
	var payload struct {
		Message string `json:"message"`
	}
	detail := ""
	if json.Unmarshal(body, &payload) == nil {
		detail = strings.TrimSpace(payload.Message)
	}
	var msg string
	switch {
	case status == 456:
		msg = "DeepL 额度已用完"
	case status == http.StatusForbidden || status == http.StatusUnauthorized:
		msg = "DeepL Key 无效或没有权限"
	case status == http.StatusTooManyRequests || status == 529:
		msg = "DeepL 请求太频繁"
	case status == http.StatusRequestEntityTooLarge:
		msg = "这段文字太长，DeepL 一次收不下"
	case status >= 500:
		msg = "DeepL 服务暂时出错"
	default:
		msg = fmt.Sprintf("DeepL 返回 %d", status)
	}
	if detail != "" {
		msg += "：" + truncate(detail, 160)
	}
	return msg
}

type deeplUsageResponse struct {
	CharacterCount       int64  `json:"character_count"`
	CharacterLimit       int64  `json:"character_limit"`
	APIKeyCharacterCount *int64 `json:"api_key_character_count"`
	APIKeyCharacterLimit *int64 `json:"api_key_character_limit"`
}

// usageState turns /v2/usage into a key's state. A limit set on the key
// itself is the one that binds it; otherwise the account's, which on Pro
// with no cost control is no limit at all.
func (u deeplUsageResponse) usageState() deeplKeyState {
	st := deeplKeyState{Known: true, Count: u.CharacterCount, Limit: u.CharacterLimit}
	if u.APIKeyCharacterLimit != nil && *u.APIKeyCharacterLimit > 0 && *u.APIKeyCharacterLimit < deeplNoLimit {
		st.Limit = *u.APIKeyCharacterLimit
		if u.APIKeyCharacterCount != nil {
			st.Count = *u.APIKeyCharacterCount
		}
	}
	if st.Limit <= 0 || st.Limit >= deeplNoLimit {
		st.Unlimited = true
	}
	st.Exhausted = !st.Unlimited && st.Count >= st.Limit
	return st
}

// deeplFetchUsage reads one key's usage from DeepL into the pool.
func (c *chatClient) deeplFetchUsage(ctx context.Context, key string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, deeplHostFor(key)+"/v2/usage", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "DeepL-Auth-Key "+strings.TrimSpace(key))
	resp, err := c.http.Do(req)
	if err != nil {
		deeplKeys.mu.Lock()
		deeplKeys.state(key).Err = "读不到用量：" + truncate(err.Error(), 80)
		deeplKeys.mu.Unlock()
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	deeplKeys.mu.Lock()
	defer deeplKeys.mu.Unlock()
	st := deeplKeys.state(key)
	if resp.StatusCode != http.StatusOK {
		de := &deeplError{Status: resp.StatusCode, Msg: deeplErrorMessage(resp.StatusCode, data)}
		st.Err = de.Msg
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
			st.Invalid = true
		}
		return de
	}
	var u deeplUsageResponse
	if err := json.Unmarshal(data, &u); err != nil {
		st.Err = "读不懂 DeepL 的用量"
		return err
	}
	*st = u.usageState()
	st.At = time.Now()
	return nil
}

// refresh reads every key's usage at once, unless a refresh is already
// running or the last one is younger than minAge.
func (p *deeplPool) refresh(ctx context.Context, c *chatClient, keys []string, minAge time.Duration) {
	keys = config.CleanKeys(keys)
	if c == nil || len(keys) == 0 {
		return
	}
	p.mu.Lock()
	if p.fetching {
		p.mu.Unlock()
		return
	}
	if minAge > 0 {
		fresh := true
		for _, k := range keys {
			if st := p.states[k]; st == nil || time.Since(st.At) > minAge {
				fresh = false
				break
			}
		}
		if fresh {
			p.mu.Unlock()
			return
		}
	}
	p.fetching = true
	p.mu.Unlock()

	var wg sync.WaitGroup
	for _, k := range keys {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			_ = c.deeplFetchUsage(ctx, k)
		}(k)
	}
	wg.Wait()
	p.mu.Lock()
	p.fetching = false
	p.mu.Unlock()
	p.changed()
}

// isFetching reports whether a refresh is running.
func (p *deeplPool) isFetching() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fetching
}

// refreshDeepLUsage reads the usage of the DeepL keys in the background,
// unless it was read within minAge.
func (a *app) refreshDeepLUsage(minAge time.Duration) {
	a.mu.Lock()
	keys := append([]string(nil), a.cfg.DeepLKeys...)
	client := a.client
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	deeplKeys.refresh(ctx, client, keys, minAge)
}

// deeplKeyLine is one key's usage in words, for the tooltip and the
// settings page.
func deeplKeyLine(v deeplKeyView) string {
	switch {
	case v.Invalid:
		return "Key 无效"
	case v.Exhausted && v.Known && !v.Unlimited:
		return fmt.Sprintf("额度已用完（%s / %s）", groupDigits(v.Count), groupDigits(v.Limit))
	case v.Exhausted:
		return "额度已用完"
	case !v.Known && v.Err != "":
		return v.Err
	case !v.Known:
		return "还没读到用量"
	case v.Unlimited:
		return "本期已用 " + groupDigits(v.Count) + " 字符，不限额"
	}
	pct := 0
	if v.Limit > 0 {
		pct = int(v.Count * 100 / v.Limit)
	}
	return fmt.Sprintf("已用 %s / %s（%d%%），剩 %s", groupDigits(v.Count), groupDigits(v.Limit), pct, formatChars(v.remaining()))
}
