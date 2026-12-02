package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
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
	cfg.IncludedApps = []string{"Safari", "Google Chrome"}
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
	if after["long_text_threshold"] != float64(500) {
		t.Error("an untouched setting changed")
	}
}
