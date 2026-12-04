package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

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

	cfg := loadConfig()
	cfg.APIKeys["deepseek"] = "sk-new"
	cfg.MonitorEnabled = true
	cfg.AppFilterMode = "exclude"
	cfg.IncludedApps = []string{"Safari", "Google Chrome"}
	cfg.ExcludedApps = []string{"Notes"}
	if err := cfg.save(); err != nil {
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
	a.cfg.AppFilterMode = "exclude"
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings

	if a.settingsForm.AppMode != 1 {
		t.Fatalf("exclude mode shows as %d", a.settingsForm.AppMode)
	}
	foundSafari, foundSelf := false, false
	for _, name := range a.settingsForm.AppChoices {
		if name == "Safari" {
			foundSafari = true
		}
		if name == "TransReader" {
			foundSelf = true
		}
	}
	if !foundSafari || foundSelf {
		t.Fatalf("app choices = %q", a.settingsForm.AppChoices)
	}

	tt := ui.NewTester(a.view, 900, 1800)
	if err := tt.Click("包含"); err != nil {
		t.Fatal(err)
	}
	if a.settingsForm.AppMode != 0 {
		t.Fatal("the include segment did not switch the mode")
	}
	if !tt.HasText("监控的应用（每行一个，可写名称或 Bundle ID；留空表示全部）") {
		t.Fatalf("include list hint missing: %q", tt.Texts())
	}
	if err := tt.Click("添加应用"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.settingsForm.Apps, "Safari") {
		t.Fatalf("the running app was not added: %q", a.settingsForm.Apps)
	}
	if err := tt.Click("读取网页"); err != nil {
		t.Fatal(err)
	}
	if len(a.settingsForm.Pages) != 1 {
		t.Fatalf("pages = %#v, status %q", a.settingsForm.Pages, a.settingsForm.PageStatus)
	}
	if err := tt.Click("添加网页"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.settingsForm.URLs, "https://example.com/article") {
		t.Fatalf("the open page was not added: %q", a.settingsForm.URLs)
	}
}

func TestAppendUniqueLine(t *testing.T) {
	got := appendUniqueLine("", "Safari")
	got = appendUniqueLine(got, "Safari")
	got = appendUniqueLine(got, "Notes")
	if got != "Safari\nNotes" {
		t.Fatalf("appendUniqueLine = %q", got)
	}
}
