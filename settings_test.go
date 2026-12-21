package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
	"transreader-go/modules/desktop"
)

// TestConfigSaveKeepsEveryKey writes the settings and reads the file back:
// nothing the Python version wrote may go missing.
func TestConfigSaveKeepsEveryKey(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".transreader")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	original := map[string]any{
		"provider": "deepseek", "api_keys": map[string]any{"deepseek": "sk-old"},
		"included_apps": []any{"Safari"}, "unknown_key": "kept",
		"long_text_threshold": 500,
	}
	data, _ := json.Marshal(original)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Load()
	cfg.APIKeys["deepseek"] = "sk-new"
	cfg.MonitorEnabled = true
	cfg.AppFilterMode = "exclude"
	cfg.IncludedApps = []string{"Safari", "Google Chrome"}
	cfg.ExcludedApps = []string{"Notes"}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}

	raw, _ := os.ReadFile(filepath.Join(dir, "config.json"))
	var after map[string]any
	if err := json.Unmarshal(raw, &after); err != nil {
		t.Fatalf("not JSON: %v", err)
	}
	if after["unknown_key"] != "kept" {
		t.Error("a key only the Python version knows was dropped")
	}
	keys, _ := after["api_keys"].(map[string]any)
	if keys["deepseek"] != "sk-new" {
		t.Errorf("api key not saved: %v", keys)
	}
	if after["monitor_enabled"] != true {
		t.Error("monitor_enabled not saved")
	}
	if after["app_filter_mode"] != "exclude" {
		t.Errorf("app_filter_mode not saved: %v", after["app_filter_mode"])
	}
	if apps, _ := after["excluded_apps"].([]any); len(apps) != 1 || apps[0] != "Notes" {
		t.Errorf("excluded_apps not saved: %v", after["excluded_apps"])
	}
	if after["long_text_threshold"] != float64(500) {
		t.Error("an untouched setting changed")
	}
}

func TestSettingsAppFilterAndBrowserPages(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.desktop = &fakeDesktop{
		runningApps: []desktop.App{
			{Name: "Safari", BundleID: "com.apple.Safari"},
			{Name: "Notes", BundleID: "com.apple.Notes"},
			{Name: "TransReader", BundleID: "com.transreader.app"},
		},
		browserPages: []desktop.BrowserPage{
			{App: "Safari", Title: "Example", URL: "https://example.com/article"},
		},
	}
	a.cfg.MonitorEnabled = true
	a.cfg.AppFilterMode = "exclude"
	a.settingsForm = a.formFromConfig()
	a.settingsForm.Section = "monitor"
	a.tab = tabSettings

	if a.settingsForm.AppMode != 1 {
		t.Fatalf("exclude mode shows as %d", a.settingsForm.AppMode)
	}
	if !hasItem(a.settingsForm.AppChoices, "Safari") || hasItem(a.settingsForm.AppChoices, "TransReader") {
		t.Fatalf("app choices = %q", a.settingsForm.AppChoices)
	}

	tt := ui.NewTester(a.view, 900, 1800)
	if err := tt.Click("只在这些应用"); err != nil {
		t.Fatal(err)
	}
	if a.settingsForm.AppMode != 0 || a.cfg.AppFilterMode != "include" {
		t.Fatalf("the include segment left mode %d, config %q", a.settingsForm.AppMode, a.cfg.AppFilterMode)
	}
	if !tt.HasText("列表为空时，所有应用都能划词。") {
		t.Fatalf("include list hint missing: %q", tt.Texts())
	}

	if err := tt.Click("添加应用…"); err != nil {
		t.Fatal(err)
	}
	if !a.settingsForm.AppPicker {
		t.Fatal("the app picker did not open")
	}
	if err := tt.Click("Safari"); err != nil {
		t.Fatal(err)
	}
	if !hasItem(a.settingsForm.Apps, "Safari") || !hasItem(a.cfg.IncludedApps, "Safari") {
		t.Fatalf("the running app was not added at once: form %q, config %q", a.settingsForm.Apps, a.cfg.IncludedApps)
	}

	if err := tt.Click("从打开的网页…"); err != nil {
		t.Fatal(err)
	}
	if len(a.settingsForm.Pages) != 1 {
		t.Fatalf("pages = %#v, status %q", a.settingsForm.Pages, a.settingsForm.PageStatus)
	}
	if err := tt.Click("Safari · Example"); err != nil {
		t.Fatal(err)
	}
	if !hasItem(a.cfg.ExcludedURLs, "example.com/article") {
		t.Fatalf("the open page was not added: %q", a.cfg.ExcludedURLs)
	}

	tt.Advance(time.Second)
	if err := tt.Click("移除 Safari"); err != nil {
		t.Fatal(err)
	}
	if len(a.cfg.IncludedApps) != 0 {
		t.Fatalf("Safari is still in the config: %q", a.cfg.IncludedApps)
	}
}

// TestSettingsSearch types in the sidebar's search: it moves to the section
// that has what was typed.
func TestSettingsSearch(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings
	a.settingsForm.Query = "端口"
	tt := ui.NewTester(a.view, 900, 900)
	tt.Frame()
	if a.settingsForm.Section != "proxy" {
		t.Fatalf("searching 端口 shows %q", a.settingsForm.Section)
	}
	if !tt.HasText("使用代理") {
		t.Fatalf("the proxy section is not shown: %q", tt.Texts())
	}
}

// TestSettingsProviderKeepsKeys switches the provider: each keeps its own
// key, and the page shows the new provider's.
func TestSettingsProviderKeepsKeys(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	a := newTestApp()
	a.cfg.Provider = "deepseek"
	a.cfg.APIKeys["deepseek"] = "sk-deep"
	a.cfg.APIKeys["kimi"] = "sk-kimi"
	a.settingsForm = a.formFromConfig()

	a.settingsForm.Provider = config.Providers["kimi"].Name
	a.settingsForm.APIKey = a.cfg.APIKeys["kimi"]
	a.commitSettings()
	cfg := config.Load()
	if cfg.Provider != "kimi" || cfg.APIKeys["kimi"] != "sk-kimi" || cfg.APIKeys["deepseek"] != "sk-deep" {
		t.Fatalf("provider %q, keys %q", cfg.Provider, cfg.APIKeys)
	}

	a.settingsForm.Model = "custom-model"
	a.commitSettings()
	if got := config.Load().Model(); got != "custom-model" {
		t.Fatalf("model = %q", got)
	}
	a.settingsForm.Model = ""
	a.commitSettings()
	if got := config.Load().Model(); got != config.Providers["kimi"].Model {
		t.Fatalf("an empty model should fall back to the default, got %q", got)
	}
}

func TestURLFragment(t *testing.T) {
	cases := map[string]string{
		"https://example.com/article/": "example.com/article",
		"http://Docs.Example.com":      "Docs.Example.com",
		"  mail.google.com  ":          "mail.google.com",
	}
	for in, want := range cases {
		got, err := urlFragment(in)
		if err != nil || got != want {
			t.Errorf("urlFragment(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "   ", "a b.com", "https://"} {
		if _, err := urlFragment(bad); err == nil {
			t.Errorf("urlFragment(%q) took it", bad)
		}
	}
}

func TestFillProxyURL(t *testing.T) {
	var f settingsState
	if !f.fillProxyURL("socks5://me:secret@127.0.0.1:1080") {
		t.Fatal("a socks5 URL was not read")
	}
	if f.ProxyType != 1 || f.ProxyHost != "127.0.0.1" || f.ProxyPort != 1080 || f.ProxyPortText != "1080" {
		t.Fatalf("filled %+v", f)
	}
	if !f.ProxyAuth || f.ProxyUser != "me" || f.ProxyPass != "secret" {
		t.Fatalf("credentials %q %q", f.ProxyUser, f.ProxyPass)
	}
	if f.fillProxyURL("ftp://host:21") {
		t.Fatal("an ftp URL was taken as a proxy")
	}
	for _, bad := range []string{"0", "65536", "port", ""} {
		if _, err := proxyPort(bad); err == nil {
			t.Errorf("proxyPort(%q) took it", bad)
		}
	}
}

func TestInsertUnique(t *testing.T) {
	got := insertUnique([]string{"a", "c"}, 1, "b")
	if strings.Join(got, ",") != "a,b,c" {
		t.Fatalf("insertUnique = %q", got)
	}
	if got := insertUnique([]string{"a"}, 0, "a"); len(got) != 1 {
		t.Fatalf("a repeat was inserted: %q", got)
	}
}
