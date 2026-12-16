package main

import (
	"time"

	"transreader-go/modules/desktop"
)

// statusReport is what /api/status answers: why the monitor does or does not
// fire, and last time it looked.
type statusReport struct {
	MonitorEnabled  bool     `json:"monitor_enabled"`
	MonitorRunning  bool     `json:"monitor_running"`
	MonitorInterval int      `json:"monitor_interval_ms"`
	Accessibility   bool     `json:"accessibility"`
	ScreenRecording bool     `json:"screen_recording"`
	NativeModule    bool     `json:"native_module"`
	AppFilterMode   string   `json:"app_filter_mode"`
	IncludedApps    []string `json:"included_apps"`
	ExcludedApps    []string `json:"excluded_apps"`
	ExcludedURLs    []string `json:"excluded_urls"`
	LastApp         string   `json:"last_app"`
	LastSeenText    string   `json:"last_seen_text"`
	LastSeenAt      string   `json:"last_seen_at"`
	LastDecision    string   `json:"last_decision"`
	SelectionAction string   `json:"selection_action"`
	BarShowing      bool     `json:"bar_showing"`
	Items           int      `json:"items"`
}

func (a *app) statusReport() statusReport {
	report := statusReport{
		MonitorEnabled:  a.cfg.MonitorEnabled,
		MonitorInterval: a.cfg.MonitorInterval,
		AppFilterMode:   a.cfg.AppFilterMode,
		IncludedApps:    a.cfg.IncludedApps,
		ExcludedApps:    a.cfg.ExcludedApps,
		ExcludedURLs:    a.cfg.ExcludedURLs,
		NativeModule:    a.desktop != nil,
		SelectionAction: a.cfg.SelectionAction,
		BarShowing:      a.currentBar() != nil,
	}
	if a.desktop != nil {
		report.Accessibility = a.desktop.Trusted(desktop.Accessibility)
		report.ScreenRecording = a.desktop.Trusted(desktop.ScreenRecording)
	}
	if a.monitor != nil {
		report.MonitorRunning = a.monitor.isRunning()
		report.LastApp, report.LastSeenText, report.LastSeenAt, report.LastDecision = a.monitor.lastSeen()
	}
	a.mu.Lock()
	report.Items = len(a.items)
	a.mu.Unlock()
	return report
}

var _ = time.Now
