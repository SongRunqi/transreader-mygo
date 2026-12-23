package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	xproxy "golang.org/x/net/proxy"

	"transreader-go/internal/config"
)

// chatClient streams chat completions from an OpenAI-compatible endpoint.
type chatClient struct {
	http *http.Client
}

func newChatClient(cfg *config.Config) (*chatClient, error) {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	raw, err := cfg.ProxyURL()
	if err != nil {
		return nil, err
	}
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("代理地址无效：%w", err)
		}
		if u.Scheme == "socks5h" || u.Scheme == "socks5" {
			var auth *xproxy.Auth
			if u.User != nil {
				pass, _ := u.User.Password()
				auth = &xproxy.Auth{User: u.User.Username(), Password: pass}
			}
			dialer, err := xproxy.SOCKS5("tcp", u.Host, auth, xproxy.Direct)
			if err != nil {
				return nil, fmt.Errorf("SOCKS5 代理不可用：%w", err)
			}
			transport.Proxy = nil
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return dialer.Dial(network, addr)
			}
		} else {
			transport.Proxy = http.ProxyURL(u)
		}
	}
	return &chatClient{http: &http.Client{Transport: transport}}, nil
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Stream   bool          `json:"stream"`
	Temp     float64       `json:"temperature"`
	// Thinking turns the model's reasoning off, which otherwise answers after
	// it: a translation has nothing to reason about, and the wait reads as a
	// stream that never started. DeepSeek takes it; other providers are left
	// alone, as an unknown field may be rejected.
	Thinking *thinking `json:"thinking,omitempty"`
	// ResponseFormat asks for a JSON object, which the provider then
	// guarantees, for the calls that want the translation JSON.
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type jsonOutputKey struct{}

// withJSONOutput marks a call whose answer is the translation JSON, so a
// provider that can be held to JSON is asked to.
func withJSONOutput(ctx context.Context) context.Context {
	return context.WithValue(ctx, jsonOutputKey{}, true)
}

// jsonObjectProviders are the built-in providers whose OpenAI-format API
// takes response_format {"type": "json_object"}. Others, the Anthropic
// format and a custom provider rely on the prompt alone.
var jsonObjectProviders = map[string]bool{"deepseek": true, "kimi": true, "glm": true}

// jsonObjectRefused remembers the endpoints that answered response_format
// with an error, so later calls there go without it.
var jsonObjectRefused sync.Map

// wantsJSONObject reports whether this call asks the provider for a JSON
// object.
func wantsJSONObject(ctx context.Context, cfg *config.Config) bool {
	if on, _ := ctx.Value(jsonOutputKey{}).(bool); !on {
		return false
	}
	if !jsonObjectProviders[cfg.ProviderName()] {
		return false
	}
	_, refused := jsonObjectRefused.Load(openAIEndpoint(cfg.BaseURL()))
	return !refused
}

type thinking struct {
	Type string `json:"type"`
}

type chatStreamChunk struct {
	Choices []struct {
		Delta struct {
			Content string `json:"content"`
		} `json:"delta"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// connDroppedMsg is what a request says when the connection to the provider
// dropped twice before any answer came: once is retried quietly.
const connDroppedMsg = "连不上翻译服务，已经重试过一次。网络恢复后点「重试」。"

// connDroppedError is a request whose connection dropped again on its retry.
type connDroppedError struct{ err error }

func (e *connDroppedError) Error() string { return connDroppedMsg }
func (e *connDroppedError) Unwrap() error { return e.err }

type retryNoticeKey struct{}

// withRetryNotice has stream call notice when it retries a request whose
// connection dropped, so whoever waits on it can say so.
func withRetryNotice(ctx context.Context, notice func()) context.Context {
	return context.WithValue(ctx, retryNoticeKey{}, notice)
}

// isConnDrop reports whether err is the connection going away under the
// request: a keep-alive connection the provider or a proxy closed while it
// sat idle reads as EOF or a reset on the next request that uses it.
func isConnDrop(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, syscall.ECONNABORTED) {
		return true
	}
	msg := err.Error()
	for _, s := range []string{"EOF", "connection reset", "broken pipe", "server closed idle connection", "forcibly closed"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

// stream sends the conversation and calls onDelta for every text delta, until
// the model finishes or ctx is cancelled. A lookup wants temp 0 — the same
// word should read the same way every time — while prose wants a little slack.
//
// A connection that drops before any of the answer arrives is tried once
// more on a fresh connection; once something has arrived, a retry would
// write it twice, so the error stands.
func (c *chatClient) stream(ctx context.Context, cfg *config.Config, system, user string, temp float64, onDelta func(string)) error {
	delivered := false
	deliver := func(s string) {
		delivered = true
		onDelta(s)
	}
	err := c.streamOnce(ctx, cfg, system, user, deliver)
	if delivered || !isConnDrop(err) || ctx.Err() != nil {
		return err
	}
	if notice, ok := ctx.Value(retryNoticeKey{}).(func()); ok && notice != nil {
		notice()
	}
	c.http.CloseIdleConnections()
	err = c.streamOnce(ctx, cfg, system, user, deliver)
	if !delivered && isConnDrop(err) && ctx.Err() == nil {
		return &connDroppedError{err: err}
	}
	return err
}

// streamOnce is one request of stream, in the API format the provider is
// set to.
func (c *chatClient) streamOnce(ctx context.Context, cfg *config.Config, system, user string, onDelta func(string)) error {
	if strings.TrimSpace(cfg.BaseURL()) == "" {
		return fmt.Errorf("还没填 %s 的接口地址", cfg.ProviderInfo().Name)
	}
	if cfg.Model() == "" {
		return fmt.Errorf("还没填 %s 的模型", cfg.ProviderInfo().Name)
	}
	if cfg.APIFormat() == config.FormatAnthropic {
		return c.streamAnthropic(ctx, cfg, system, user, onDelta)
	}
	return c.streamOpenAI(ctx, cfg, system, user, onDelta)
}

// openAIEndpoint is the chat completions URL under a base URL, which may
// already be the full endpoint.
func openAIEndpoint(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	return base + "/chat/completions"
}

// streamOpenAI is one request to an OpenAI-compatible chat completions API.
func (c *chatClient) streamOpenAI(ctx context.Context, cfg *config.Config, system, user string, onDelta func(string)) error {
	jsonObject := wantsJSONObject(ctx, cfg)
	err := c.streamOpenAIWith(ctx, cfg, system, user, jsonObject, onDelta)
	var rejected *formatRejectedError
	if jsonObject && errors.As(err, &rejected) {
		// This endpoint does not take response_format after all: ask
		// again without it, and do not ask there again.
		jsonObjectRefused.Store(openAIEndpoint(cfg.BaseURL()), true)
		return c.streamOpenAIWith(ctx, cfg, system, user, false, onDelta)
	}
	return err
}

// formatRejectedError is a 400 answer to a request that asked for a JSON
// object.
type formatRejectedError struct{ err error }

func (e *formatRejectedError) Error() string { return e.err.Error() }
func (e *formatRejectedError) Unwrap() error { return e.err }

func (c *chatClient) streamOpenAIWith(ctx context.Context, cfg *config.Config, system, user string, jsonObject bool, onDelta func(string)) error {
	req0 := chatRequest{
		Model: cfg.Model(),
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Stream: true,
		Temp:   0.3,
	}
	if cfg.ThinkingDisabled() && strings.HasPrefix(strings.ToLower(cfg.BaseURL()), "https://api.deepseek.com") {
		req0.Thinking = &thinking{Type: "disabled"}
	}
	if jsonObject {
		req0.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	body, err := json.Marshal(req0)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, openAIEndpoint(cfg.BaseURL()), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey())

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		err := fmt.Errorf("%s 返回 %d：%s", cfg.ProviderInfo().Name, resp.StatusCode, apiErrorMessage(body))
		if jsonObject && resp.StatusCode == http.StatusBadRequest {
			return &formatRejectedError{err: err}
		}
		return err
	}

	reader := bufio.NewReaderSize(resp.Body, 64*1024)
	got := false
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(line, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				if payload == "[DONE]" {
					return nil
				}
				var chunk chatStreamChunk
				if json.Unmarshal([]byte(payload), &chunk) == nil {
					if chunk.Error != nil && chunk.Error.Message != "" {
						return fmt.Errorf("%s", chunk.Error.Message)
					}
					for _, choice := range chunk.Choices {
						if choice.Delta.Content != "" {
							got = true
							onDelta(choice.Delta.Content)
						}
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				if !got {
					// The body ended before a word of the answer: the
					// connection went, not the answer.
					return io.ErrUnexpectedEOF
				}
				return nil
			}
			return err
		}
	}
}

// apiErrorMessage reads what went wrong from a provider's error response: its
// JSON "message" when it has one, so the card shows a sentence rather than a
// page of JSON.
func apiErrorMessage(body []byte) string {
	var payload struct {
		Error struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if json.Unmarshal(body, &payload) == nil {
		if msg := strings.TrimSpace(payload.Error.Message); msg != "" {
			return truncate(msg, 240)
		}
		if msg := strings.TrimSpace(payload.Message); msg != "" {
			return truncate(msg, 240)
		}
	}
	text := strings.TrimSpace(string(body))
	if text == "" {
		return "没有返回内容"
	}
	return truncate(text, 240)
}
