package main

import (
	"strings"

	"github.com/egoist/mygo/ui"

	"transreader-go/modules/desktop"
)

// settingsState is what the settings window edits, a copy of the config so
// Cancel leaves it alone.
type settingsState struct {
	Provider       string
	Providers      []string
	APIKey         string
	Model          string
	DisplayMode    int // 0 read, 1 analyze
	Monitor        bool
	MonitorSeconds float64
	Apps           string
	URLs           string
	ProxyEnabled   bool
	ProxyType      int // 0 http, 1 socks5
	ProxyHost      string
	ProxyPort      float64
	ProxyUser      string
	ProxyPass      string
	Dirty          bool
}

// showSettings brings the settings tab up in the main window.
func (a *app) showSettings() {
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings
	a.focusWindow()
	a.refresh()
}

func (a *app) formFromConfig() settingsState {
	keys := make([]string, 0, len(providers))
	for _, id := range []string{"deepseek", "minimax", "glm", "kimi"} {
		keys = append(keys, providers[id].Name)
	}
	display := 0
	if a.cfg.DisplayMode == "analyze" {
		display = 1
	}
	interval := float64(a.cfg.MonitorInterval) / 1000
	if interval <= 0 {
		interval = 0.5
	}
	return settingsState{
		Provider:       a.cfg.provider().Name,
		Providers:      keys,
		APIKey:         a.cfg.apiKey(),
		Model:          a.cfg.model(),
		DisplayMode:    display,
		Monitor:        a.cfg.MonitorEnabled,
		MonitorSeconds: interval,
		Apps:           strings.Join(a.cfg.IncludedApps, "\n"),
		URLs:           strings.Join(a.cfg.ExcludedURLs, "\n"),
		ProxyEnabled:   a.cfg.ProxyEnabled,
		ProxyType:      map[string]int{"http": 0, "socks5": 1}[a.cfg.ProxyType],
		ProxyHost:      a.cfg.ProxyHost,
		ProxyPort:      float64(a.cfg.ProxyPort),
		ProxyUser:      a.cfg.ProxyUsername,
		ProxyPass:      a.cfg.ProxyPassword,
	}
}

// settingsView draws the settings tab, inside the main window.
func (a *app) settingsView(c *ui.Context, pal palette) {
	form := &a.settingsForm

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 10).Gap(22).MaxWidth(900).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Text(c, "设置").FontSize(16).FontWeight(600).TextColor(pal.text)
					ui.Text(c, "改动在点「保存」后生效").
						FontSize(11).TextColor(pal.muted)
				})
				// ─── 服务商 ───
				section(c, pal, "AI 服务商", func() {
					row(c, pal, "服务商", func() {
						ui.Select(c, &form.Provider, form.Providers).Width(200)
					})
					row(c, pal, "API Key", func() {
						ui.TextInput(c, &form.APIKey).Placeholder("sk-…").Width(300).Password()
					})
					row(c, pal, "模型", func() {
						ui.TextInput(c, &form.Model).Placeholder("默认模型").Width(300)
					})
				})

				// ─── 显示 ───
				section(c, pal, "显示", func() {
					row(c, pal, "翻译卡片", func() {
						ui.Segmented(c, &form.DisplayMode, "阅读模式", "分析模式").Width(220)
					})
					ui.Text(c, "阅读模式先显示原句与译文，分析模式先显示语法树。").
						FontSize(11).TextColor(pal.muted)
				})

				// ─── 划词监控 ───
				section(c, pal, "划词监控", func() {
					row(c, pal, "启用", func() {
						ui.Switch(c, &form.Monitor)
					})
					row(c, pal, "轮询间隔（秒）", func() {
						ui.NumberInput(c, &form.MonitorSeconds, 0.1, 5, 0.1).Width(120)
					})
					label(c, pal, "监控的应用（每行一个，留空表示全部）")
					ui.TextArea(c, &form.Apps).Height(110).FontSize(12)
					label(c, pal, "排除的网址（每行一个）")
					ui.TextArea(c, &form.URLs).Height(90).FontSize(12)
				})

				// ─── 权限 ───
				section(c, pal, "权限", func() {
					permissionRow(c, pal, a, "辅助功能（划词、写作辅助）", desktop.Accessibility)
					permissionRow(c, pal, a, "屏幕录制（截图翻译）", desktop.ScreenRecording)
				})

				// ─── 网络代理 ───
				section(c, pal, "网络代理", func() {
					row(c, pal, "启用", func() { ui.Switch(c, &form.ProxyEnabled) })
					row(c, pal, "类型", func() {
						ui.Segmented(c, &form.ProxyType, "HTTP", "SOCKS5").Width(180)
					})
					row(c, pal, "主机", func() {
						ui.TextInput(c, &form.ProxyHost).Width(200)
					})
					row(c, pal, "端口", func() {
						ui.NumberInput(c, &form.ProxyPort, 1, 65535, 1).Width(120)
					})
					row(c, pal, "用户名", func() {
						ui.TextInput(c, &form.ProxyUser).Width(200)
					})
					row(c, pal, "密码", func() {
						ui.TextInput(c, &form.ProxyPass).Width(200).Password()
					})
				})

				// ─── 按钮 ───
				ui.Row(c).Gap(10).Justify(ui.End).Children(func() {
					if ui.Button(c, "还原").Clicked() {
						a.settingsForm = a.formFromConfig()
					}
					if ui.PrimaryButton(c, "保存").Clicked() {
						a.applySettings(*form)
						a.setStatus("设置已保存")
					}
				})
			})
	})
}

func section(c *ui.Context, pal palette, title string, body func()) {
	ui.Column(c).Gap(10).Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(pal.muted)
		ui.Column(c).Gap(8).Padding(14).Radius(10).
			Background(pal.tertiary).Border(1, pal.border).
			Children(body)
	})
}

func row(c *ui.Context, pal palette, label string, control func()) {
	ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(pal.text).Width(110)
		control()
	})
}

func label(c *ui.Context, pal palette, text string) {
	ui.Text(c, text).FontSize(12).TextColor(pal.text)
}

func permissionRow(c *ui.Context, pal palette, a *app, title string, p desktop.Permission) {
	granted := a.desktop != nil && a.desktop.Trusted(p)
	ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, title).FontSize(12).TextColor(pal.text).Grow(1)
		if granted {
			ui.Text(c, "已授权").FontSize(12).TextColor(pal.roleV)
			return
		}
		if ui.Button(c, "去授权").Clicked() && a.desktop != nil {
			a.showPermissionGuide(p)
		}
	})
}

// applySettings writes the form back into the config.
func (a *app) applySettings(form settingsState) {

	for id, p := range providers {
		if p.Name == form.Provider {
			a.cfg.Provider = id
			break
		}
	}
	a.cfg.APIKeys[a.cfg.providerName()] = strings.TrimSpace(form.APIKey)
	if strings.TrimSpace(form.Model) != "" {
		a.cfg.CustomModels[a.cfg.providerName()] = strings.TrimSpace(form.Model)
	}
	if form.DisplayMode == 1 {
		a.cfg.DisplayMode = "analyze"
	} else {
		a.cfg.DisplayMode = "read"
	}
	a.cfg.MonitorEnabled = form.Monitor
	a.cfg.MonitorInterval = int(form.MonitorSeconds * 1000)
	a.cfg.IncludedApps = splitLines(form.Apps)
	a.cfg.ExcludedURLs = splitLines(form.URLs)
	a.cfg.ProxyEnabled = form.ProxyEnabled
	if form.ProxyType == 1 {
		a.cfg.ProxyType = "socks5"
	} else {
		a.cfg.ProxyType = "http"
	}
	a.cfg.ProxyHost = form.ProxyHost
	a.cfg.ProxyPort = int(form.ProxyPort)
	a.cfg.ProxyUsername = form.ProxyUser
	a.cfg.ProxyPassword = form.ProxyPass

	if err := a.cfg.save(); err != nil {
		go a.setStatus("保存失败：" + err.Error())
		return
	}
	// The proxy and the provider may have changed: rebuild the client.
	if client, err := newChatClient(a.cfg); err == nil {
		a.client = client
	}
	go a.applyMonitorState()
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func max(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
