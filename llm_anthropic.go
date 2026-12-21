package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"transreader-go/internal/config"
)

// anthropicVersion is the Messages API version sent with every request.
const anthropicVersion = "2023-06-01"

// anthropicRequest is a Messages API request. Temperature is left out: the
// current Claude models reject sampling settings, and a translation does
// well without one.
type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system,omitempty"`
	Messages  []chatMessage      `json:"messages"`
	Stream    bool               `json:"stream"`
	Output    *anthropicOutput   `json:"output_config,omitempty"`
	Thinking  *anthropicThinking `json:"thinking,omitempty"`
}

type anthropicOutput struct {
	Effort string `json:"effort,omitempty"`
}

type anthropicThinking struct {
	Type string `json:"type"`
}

// anthropicEvent is one server-sent event of a streamed Messages response;
// only the fields TransReader reads.
type anthropicEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type       string `json:"type"`
		Text       string `json:"text"`
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// anthropicEndpoint is the Messages URL under a base URL. The base is the
// one the Anthropic SDKs take (https://api.anthropic.com, or a provider's
// …/anthropic); a base ending in /v1, or the full endpoint, works too.
func anthropicEndpoint(base string) string {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	switch {
	case strings.HasSuffix(base, "/messages"):
		return base
	case strings.HasSuffix(base, "/v1"):
		return base + "/messages"
	}
	return base + "/v1/messages"
}

// isAnthropicHost reports whether base is Anthropic's own API, which takes
// fields the compatible APIs of other providers may not.
func isAnthropicHost(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	return err == nil && strings.EqualFold(u.Hostname(), "api.anthropic.com")
}

var claudeModelRe = regexp.MustCompile(`^claude-(opus|sonnet|haiku|fable|mythos)-(\d+)(?:-(\d+))?`)

// claudeTakesEffort reports whether a Claude model takes the effort setting:
// Claude 5 models do, and of Claude 4 only Opus 4.5 on and Sonnet 4.6 on.
func claudeTakesEffort(model string) bool {
	m := claudeModelRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(model)))
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[2])
	minor, _ := strconv.Atoi(m[3])
	switch {
	case major >= 5:
		return true
	case major == 4 && m[1] == "opus":
		return minor >= 5
	case major == 4 && m[1] == "sonnet":
		return minor >= 6
	}
	return false
}

// anthropicBody builds the request for the provider in use.
func anthropicBody(cfg *config.Config, system, user string) anthropicRequest {
	req := anthropicRequest{
		Model:    cfg.Model(),
		System:   system,
		Messages: []chatMessage{{Role: "user", Content: user}},
		Stream:   true,
		// The compatible APIs cap the output well below Claude's; 8192 is
		// within all of them and ample for a passage's analysis.
		MaxTokens: 8192,
	}
	if isAnthropicHost(cfg.BaseURL()) {
		req.MaxTokens = 32000
		if cfg.ThinkingDisabled() && claudeTakesEffort(req.Model) {
			// Current Claude models think, and the newest refuse to have it
			// turned off; low effort keeps the wait short.
			req.Output = &anthropicOutput{Effort: "low"}
		}
	} else if cfg.ThinkingDisabled() {
		// DeepSeek, GLM, Kimi and MiniMax take thinking "disabled".
		req.Thinking = &anthropicThinking{Type: "disabled"}
	}
	return req
}

// streamAnthropic is one request to an Anthropic-compatible Messages API.
func (c *chatClient) streamAnthropic(ctx context.Context, cfg *config.Config, system, user string, onDelta func(string)) error {
	body, err := json.Marshal(anthropicBody(cfg, system, user))
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicEndpoint(cfg.BaseURL()), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("anthropic-version", anthropicVersion)
	req.Header.Set("x-api-key", cfg.APIKey())
	if !isAnthropicHost(cfg.BaseURL()) {
		// Kimi and MiniMax read the key from a bearer token; DeepSeek and
		// GLM take either.
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey())
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("%s 返回 %d：%s", cfg.ProviderInfo().Name, resp.StatusCode, apiErrorMessage(body))
	}
	return readAnthropicStream(resp.Body, onDelta)
}

// readAnthropicStream reads the text out of a streamed Messages response.
// Thinking deltas are skipped: only the answer is shown.
func readAnthropicStream(r io.Reader, onDelta func(string)) error {
	reader := bufio.NewReaderSize(r, 64*1024)
	got := false
	for {
		line, err := reader.ReadString('\n')
		if len(line) > 0 {
			line = strings.TrimRight(line, "\r\n")
			if strings.HasPrefix(line, "data:") {
				payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				var ev anthropicEvent
				if json.Unmarshal([]byte(payload), &ev) == nil {
					switch ev.Type {
					case "content_block_delta":
						if ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
							got = true
							onDelta(ev.Delta.Text)
						}
					case "message_delta":
						if ev.Delta.StopReason == "refusal" && !got {
							return fmt.Errorf("模型拒绝回答这段内容")
						}
					case "message_stop":
						return nil
					case "error":
						msg := "服务返回了错误"
						if ev.Error != nil && strings.TrimSpace(ev.Error.Message) != "" {
							msg = truncate(strings.TrimSpace(ev.Error.Message), 240)
						}
						return fmt.Errorf("%s", msg)
					}
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				if !got {
					return io.ErrUnexpectedEOF
				}
				return nil
			}
			return err
		}
	}
}
