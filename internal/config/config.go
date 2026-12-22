// Package config reads and writes ~/.transreader/config.json and holds
// the providers, engines and default shortcuts the app knows.
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// API formats a provider can be spoken to in: OpenAI's chat completions, or
// Anthropic's Messages API. Most providers serve both, each at its own URL.
const (
	FormatOpenAI    = "openai"
	FormatAnthropic = "anthropic"
)

// Provider is a model service TransReader talks to.
type Provider struct {
	Name string
	// BaseURL is where its OpenAI-compatible API is, and AnthropicURL where
	// its Anthropic-compatible one is; empty when it has none.
	BaseURL      string
	Model        string
	AnthropicURL string
	// Format is the API format used until the reader picks another.
	Format string
}

var Providers = map[string]Provider{
	"deepseek":  {"DeepSeek", "https://api.deepseek.com/v1", "deepseek-chat", "https://api.deepseek.com/anthropic", FormatOpenAI},
	"minimax":   {"MiniMax", "https://api.minimax.chat/v1", "MiniMax-M2.5", "https://api.minimax.cn/anthropic", FormatOpenAI},
	"glm":       {"GLM", "https://open.bigmodel.cn/api/paas/v4", "glm-4-flash", "https://open.bigmodel.cn/api/anthropic", FormatOpenAI},
	"kimi":      {"Kimi", "https://api.moonshot.cn/v1", "moonshot-v1-auto", "https://api.moonshot.cn/anthropic", FormatOpenAI},
	"anthropic": {"Anthropic", "https://api.anthropic.com/v1", "claude-opus-5-5", "https://api.anthropic.com", FormatAnthropic},
	// custom is any other service: the reader gives its address, format and
	// Model.
	"custom": {"自定义", "", "", "", FormatOpenAI},
}

// ProviderOrder is the order the settings page lists the providers in.
var ProviderOrder = []string{"deepseek", "minimax", "glm", "kimi", "anthropic", "custom"}

// Translation engines: "ai" has the model translate and analyse; "deepl"
// has DeepL translate, and the model only analyse the grammar.
const (
	EngineAI    = "ai"
	EngineDeepL = "deepl"
)

// The display modes: "translate" shows the translation alone and asks for no
// grammar, "analyze" adds the structure, tense, grammar tree and tip under
// each sentence.
const (
	DisplayTranslate = "translate"
	DisplayAnalyze   = "analyze"
)

// NormalizeDisplayMode maps a display mode from any version of the config to
// one of the two this app has. The old "read" mode (sentence first, grammar
// under it) is what "analyze" shows now, and the old "analyze" (grammar tree
// first) is gone, so both become "analyze".
func NormalizeDisplayMode(mode string) string {
	if strings.TrimSpace(strings.ToLower(mode)) == DisplayTranslate {
		return DisplayTranslate
	}
	return DisplayAnalyze
}

var DefaultShortcuts = map[string]string{
	"capture_translate": ShortcutMods + "+t",
	"toggle_window":     ShortcutMods + "+w",
	// Pinning the window and switching the monitor have no shortcut until
	// the reader gives them one: each toggle is a menu item away, and every
	// default taken globally is one more chance to clash with another app.
	"toggle_pin":        "",
	"toggle_monitor":    "",
	"enhance_translate": ShortcutMods + "+e",
	"paste_translate":   ShortcutMods + "+v",
}

// ShortcutSettings lists the global shortcuts in the order the settings page
// shows them.
var ShortcutSettings = []struct {
	Action string
	Label  string
}{
	{"capture_translate", "截取翻译"},
	{"enhance_translate", "写作辅助"},
	{"paste_translate", "翻译剪贴板"},
	{"toggle_window", "显示窗口"},
	{"toggle_pin", "窗口置顶"},
	{"toggle_monitor", "划词监控"},
}

// Config mirrors the config.json the Python version writes, so both read the
// same file in ~/.transreader.
type Config struct {
	Provider     string            `json:"provider"`
	APIKeys      map[string]string `json:"api_keys"`
	CustomModels map[string]string `json:"custom_models"`
	// APIFormats is the API format picked per provider ("openai" or
	// "anthropic"); a provider not in it uses its own default.
	APIFormats map[string]string `json:"api_formats"`
	// BaseURLs is an address the reader gave per provider, used in place of
	// the built-in one for the format picked.
	BaseURLs map[string]string `json:"base_urls"`
	// Engine is what translates: "ai" or "deepl".
	Engine string `json:"translate_engine"`
	// DeepLKeys are the DeepL API keys, tried in order: one whose quota is
	// used up hands over to the next.
	DeepLKeys         []string          `json:"deepl_api_keys"`
	DisplayMode       string            `json:"display_mode"`
	RequestTimeout    int               `json:"request_timeout"`
	SystemPrompt      *string           `json:"system_prompt"`
	ProxyEnabled      bool              `json:"proxy_enabled"`
	ProxyType         string            `json:"proxy_type"`
	ProxyHost         string            `json:"proxy_host"`
	ProxyPort         int               `json:"proxy_port"`
	ProxyUsername     string            `json:"proxy_username"`
	ProxyPassword     string            `json:"proxy_password"`
	Shortcuts         map[string]string `json:"shortcuts"`
	Port              int               `json:"port"`
	LongTextThreshold int               `json:"long_text_threshold"`

	// Selection monitoring.
	MonitorEnabled bool     `json:"monitor_enabled"`
	AppFilterMode  string   `json:"app_filter_mode"` // "include" or "exclude"
	IncludedApps   []string `json:"included_apps"`
	ExcludedApps   []string `json:"excluded_apps"`
	ExcludedURLs   []string `json:"excluded_urls"`
	// SelectionAction is what a selection the monitor takes does: "bar"
	// shows the selection bar beside it, "auto" opens the result card
	// beside it at once. Either way the answer shows where the text is.
	SelectionAction string `json:"selection_action"`
	// CardGrammarHidden keeps the grammar of the result card folded, as the
	// reader last left it: some only want the translation there.
	CardGrammarHidden bool `json:"card_grammar_hidden"`
	// CardTreeExpanded opens the grammar tree in the result card down to
	// its second level, as the main window does, rather than with only its
	// top level showing.
	CardTreeExpanded bool `json:"card_tree_expanded"`

	// Notification toggles.
	NotificationsEnabled      bool `json:"notifications_enabled"`
	NotifyOnError             bool `json:"notify_on_error"`
	NotifyOnTranslationDone   bool `json:"notify_on_translation_done"`
	NotifyOnLongOperation     bool `json:"notify_on_long_operation"`
	LongOperationThresholdSec int  `json:"long_operation_threshold_seconds"`

	DebugMode bool   `json:"debug_mode"`
	Thinking  *bool  `json:"thinking"`
	VocabFile string `json:"vocab_file"`

	// WritingReviewEnabled keeps the grammar fixes made by the writing assist,
	// which are the clearest evidence of the grammar the user gets wrong. It is
	// off by default: the corrections hold text the user was writing.
	WritingReviewEnabled bool `json:"writing_review_enabled"`
}

func Dir() string {
	if dir := strings.TrimSpace(os.Getenv("TR_CONFIG_DIR")); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		home = "."
	}
	return filepath.Join(home, ".transreader")
}

func Path() string { return filepath.Join(Dir(), "config.json") }

// Load reads the shared config, filling in the defaults the Python
// version would have written.
func Load() *Config {
	cfg := &Config{
		Provider:          "deepseek",
		APIKeys:           map[string]string{},
		CustomModels:      map[string]string{},
		APIFormats:        map[string]string{},
		BaseURLs:          map[string]string{},
		Engine:            EngineAI,
		DisplayMode:       DisplayAnalyze,
		RequestTimeout:    120,
		ProxyType:         "http",
		ProxyPort:         7890,
		Shortcuts:         map[string]string{},
		Port:              15487,
		LongTextThreshold: 500,
		AppFilterMode:     "include",
		SelectionAction:   "bar",
		VocabFile:         filepath.Join(Dir(), "vocab.canvas"),
	}
	data, err := os.ReadFile(Path())
	if err == nil {
		_ = json.Unmarshal(data, cfg)
	}
	if cfg.APIKeys == nil {
		cfg.APIKeys = map[string]string{}
	}
	if cfg.CustomModels == nil {
		cfg.CustomModels = map[string]string{}
	}
	if cfg.APIFormats == nil {
		cfg.APIFormats = map[string]string{}
	}
	if cfg.BaseURLs == nil {
		cfg.BaseURLs = map[string]string{}
	}
	if cfg.Engine != EngineDeepL {
		cfg.Engine = EngineAI
	}
	cfg.DeepLKeys = CleanKeys(cfg.DeepLKeys)
	cfg.DisplayMode = NormalizeDisplayMode(cfg.DisplayMode)
	if cfg.AppFilterMode != "exclude" {
		cfg.AppFilterMode = "include"
	}
	if cfg.SelectionAction != "auto" {
		cfg.SelectionAction = "bar"
	}
	MigrateShortcuts(cfg.Shortcuts)
	for k, v := range DefaultShortcuts {
		if _, ok := cfg.Shortcuts[k]; !ok {
			cfg.Shortcuts[k] = v
		}
	}
	return cfg
}

// Save patches the keys this app owns into the existing file, leaving the
// settings only the Python version knows untouched.
func (c *Config) Save() error {
	raw := map[string]any{}
	if data, err := os.ReadFile(Path()); err == nil {
		_ = json.Unmarshal(data, &raw)
	}
	raw["provider"] = c.Provider
	raw["api_keys"] = c.APIKeys
	raw["custom_models"] = c.CustomModels
	raw["api_formats"] = c.APIFormats
	raw["base_urls"] = c.BaseURLs
	raw["translate_engine"] = c.Engine
	raw["deepl_api_keys"] = CleanKeys(c.DeepLKeys)
	raw["display_mode"] = NormalizeDisplayMode(c.DisplayMode)
	raw["shortcuts"] = c.Shortcuts
	raw["monitor_enabled"] = c.MonitorEnabled
	raw["app_filter_mode"] = c.AppFilterMode
	raw["included_apps"] = c.IncludedApps
	raw["excluded_apps"] = c.ExcludedApps
	raw["excluded_urls"] = c.ExcludedURLs
	raw["selection_action"] = c.SelectionAction
	raw["card_grammar_hidden"] = c.CardGrammarHidden
	raw["card_tree_expanded"] = c.CardTreeExpanded
	raw["proxy_enabled"] = c.ProxyEnabled
	raw["proxy_type"] = c.ProxyType
	raw["proxy_host"] = c.ProxyHost
	raw["proxy_port"] = c.ProxyPort
	raw["proxy_username"] = c.ProxyUsername
	raw["proxy_password"] = c.ProxyPassword
	raw["notifications_enabled"] = c.NotificationsEnabled
	raw["notify_on_error"] = c.NotifyOnError
	raw["notify_on_translation_done"] = c.NotifyOnTranslationDone
	raw["thinking"] = c.Thinking != nil && *c.Thinking
	raw["writing_review_enabled"] = c.WritingReviewEnabled
	out, err := json.MarshalIndent(raw, "", "  ")
	if err != nil {
		return err
	}
	dir := Dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return os.WriteFile(Path(), out, 0o644)
}

// ProviderName is the provider in use, falling back to DeepSeek.
func (c *Config) ProviderName() string {
	if _, ok := Providers[c.Provider]; ok {
		return c.Provider
	}
	return "deepseek"
}

func (c *Config) ProviderInfo() Provider { return Providers[c.ProviderName()] }

// APIKey is the key saved for the provider in use.
func (c *Config) APIKey() string { return c.APIKeys[c.ProviderName()] }

// Model is the custom model for the provider, or its default.
func (c *Config) Model() string {
	if m := strings.TrimSpace(c.CustomModels[c.ProviderName()]); m != "" {
		return m
	}
	return c.ProviderInfo().Model
}

// APIFormat is the API format the provider in use is spoken to in.
func (c *Config) APIFormat() string {
	return c.FormatFor(c.ProviderName())
}

func (c *Config) FormatFor(id string) string {
	switch c.APIFormats[id] {
	case FormatOpenAI, FormatAnthropic:
		return c.APIFormats[id]
	}
	if f := Providers[id].Format; f != "" {
		return f
	}
	return FormatOpenAI
}

// BaseURL is the address of the provider in use: the one the reader gave,
// or the built-in one for the format picked.
func (c *Config) BaseURL() string {
	id := c.ProviderName()
	return c.BaseURLFor(id, c.FormatFor(id))
}

func (c *Config) BaseURLFor(id, format string) string {
	if u := strings.TrimSpace(c.BaseURLs[id]); u != "" {
		return u
	}
	return DefaultBaseURL(id, format)
}

// DefaultBaseURL is the built-in address of a provider in a format.
func DefaultBaseURL(id, format string) string {
	p := Providers[id]
	if format == FormatAnthropic {
		return p.AnthropicURL
	}
	return p.BaseURL
}

// UseDeepL reports whether DeepL translates, the model only analysing.
func (c *Config) UseDeepL() bool { return c.Engine == EngineDeepL }

// TranslateOnly reports whether the display mode wants the translation
// alone, with no grammar asked for or shown.
func (c *Config) TranslateOnly() bool {
	return NormalizeDisplayMode(c.DisplayMode) == DisplayTranslate
}

// AIReady reports whether a model can be asked: it has a key, and an
// address to send it to.
func (c *Config) AIReady() bool {
	return strings.TrimSpace(c.APIKey()) != "" && strings.TrimSpace(c.BaseURL()) != "" && c.Model() != ""
}

// CleanKeys trims the keys and drops empty and repeated ones, keeping their
// order.
func CleanKeys(keys []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, k := range keys {
		k = strings.TrimSpace(k)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, k)
	}
	return out
}

func (c *Config) Timeout() time.Duration {
	if c.RequestTimeout <= 0 {
		return 120 * time.Second
	}
	return time.Duration(c.RequestTimeout) * time.Second
}

// ProxyURL is the proxy settings as a URL for net/http, empty when off.
func (c *Config) ProxyURL() (string, error) {
	if !c.ProxyEnabled || c.ProxyHost == "" {
		return "", nil
	}
	scheme := "http"
	if c.ProxyType == "socks5" {
		// socks5h resolves the host through the proxy, as the Python version does.
		scheme = "socks5h"
	}
	auth := ""
	if c.ProxyUsername != "" {
		auth = c.ProxyUsername
		if c.ProxyPassword != "" {
			auth += ":" + c.ProxyPassword
		}
		auth += "@"
	}
	port := c.ProxyPort
	if port == 0 {
		port = 7890
	}
	return fmt.Sprintf("%s://%s%s:%d", scheme, auth, c.ProxyHost, port), nil
}

// ThinkingDisabled reports whether the model's reasoning is turned off, which
// it is unless the config asks for it.
func (c *Config) ThinkingDisabled() bool { return c.Thinking == nil || !*c.Thinking }

// VocabPath is the vocabulary file, with ~ expanded.
func (c *Config) VocabPath() string {
	if c.VocabFile == "" {
		return filepath.Join(Dir(), "vocab.canvas")
	}
	if strings.HasPrefix(c.VocabFile, "~/") {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, c.VocabFile[2:])
	}
	return c.VocabFile
}

// AppsExcluded reports whether the app lists name the apps not to monitor,
// rather than the apps to monitor.
func (c *Config) AppsExcluded() bool { return c.AppFilterMode == "exclude" }

// Shortcut returns the saved shortcut for an action, defaulting to the
// built-in one.
// oldDefaultShortcuts are the shortcuts earlier versions gave, which a config
// saved by them still holds: the system and common apps use several of them.
var oldDefaultShortcuts = map[string]string{
	"capture_translate": OldShortcutMods + "+t",
	"toggle_window":     OldShortcutMods + "+w",
	"toggle_pin":        OldShortcutMods + "+p",
	"toggle_monitor":    OldShortcutMods + "+m",
	"enhance_translate": OldShortcutMods + "+e",
	"paste_translate":   OldShortcutMods + "+v",
}

// MigrateShortcuts moves a shortcut still set to an earlier version's default
// to today's. One the reader recorded themselves stays.
func MigrateShortcuts(saved map[string]string) {
	for action, old := range oldDefaultShortcuts {
		if have, ok := saved[action]; ok && strings.EqualFold(strings.TrimSpace(have), old) {
			saved[action] = DefaultShortcuts[action]
		}
	}
}

func (c *Config) Shortcut(action string) string {
	if s := strings.TrimSpace(c.Shortcuts[action]); s != "" {
		return s
	}
	return DefaultShortcuts[action]
}

// SelectionBarEnabled reports whether a selection in another app shows the
// bar, rather than opening the result card at once.
func (c *Config) SelectionBarEnabled() bool { return c.SelectionAction != "auto" }
