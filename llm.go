package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	xproxy "golang.org/x/net/proxy"
)

// chatClient streams chat completions from an OpenAI-compatible endpoint.
type chatClient struct {
	http *http.Client
}

func newChatClient(cfg *Config) (*chatClient, error) {
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	}
	raw, err := cfg.proxyURL()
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

// stream sends the conversation and calls onDelta for every text delta, until
// the model finishes or ctx is cancelled. A lookup wants temp 0 — the same
// word should read the same way every time — while prose wants a little slack.
func (c *chatClient) stream(ctx context.Context, cfg *Config, system, user string, temp float64, onDelta func(string)) error {
	req0 := chatRequest{
		Model: cfg.model(),
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Stream: true,
		Temp:   0.3,
	}
	if cfg.ThinkingDisabled() && strings.HasPrefix(strings.ToLower(cfg.provider().BaseURL), "https://api.deepseek.com") {
		req0.Thinking = &thinking{Type: "disabled"}
	}
	body, err := json.Marshal(req0)
	if err != nil {
		return err
	}
	endpoint := strings.TrimRight(cfg.provider().BaseURL, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+cfg.apiKey())

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s 返回 %d：%s", cfg.provider().Name, resp.StatusCode, apiErrorMessage(body))
	}

	reader := bufio.NewReaderSize(resp.Body, 64*1024)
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
							onDelta(choice.Delta.Content)
						}
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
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
