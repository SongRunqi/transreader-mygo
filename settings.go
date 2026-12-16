package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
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
	AppMode        int // 0 include, 1 exclude
	SelectAction   int // 0 the selection bar, 1 translate at once
	Apps           string
	ExcludedApps   string
	AppChoices     []string
	AppChoice      string
	Pages          []pageChoice
	PageChoice     string
	PageStatus     string
	URLs           string
	ProxyEnabled   bool
	ProxyType      int // 0 http, 1 socks5
	ProxyHost      string
	ProxyPort      float64
	ProxyUser      string
	ProxyPass      string
	Shortcuts      []shortcutSetting
	AutoUpdate     bool
	WritingReview  bool
	Dirty          bool
}

// shortcutSetting is one row of the settings page's shortcut list.
type shortcutSetting struct {
	Action string
	Label  string
	Accel  string
}

// pageChoice is a page open in a browser, offered to add to the excluded
// URLs.
type pageChoice struct {
	Label string
	URL   string
}

// showSettings brings the settings tab up in the main window.
func (a *app) showSettings() {
	a.stopRecording()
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
	appMode := 0
	if a.cfg.appsExcluded() {
		appMode = 1
	}
	selectAction := 0
	if !a.cfg.selectionBarEnabled() {
		selectAction = 1
	}
	appChoices := a.runningAppChoices()
	appChoice := ""
	if len(appChoices) > 0 {
		appChoice = appChoices[0]
	}
	shortcuts := make([]shortcutSetting, 0, len(shortcutSettings))
	for _, sc := range shortcutSettings {
		shortcuts = append(shortcuts, shortcutSetting{
			Action: sc.Action,
			Label:  sc.Label,
			Accel:  a.cfg.shortcut(sc.Action),
		})
	}
	return settingsState{
		Provider:       a.cfg.provider().Name,
		Providers:      keys,
		APIKey:         a.cfg.apiKey(),
		Model:          a.cfg.model(),
		DisplayMode:    display,
		Monitor:        a.cfg.MonitorEnabled,
		MonitorSeconds: interval,
		AppMode:        appMode,
		SelectAction:   selectAction,
		Apps:           strings.Join(a.cfg.IncludedApps, "\n"),
		ExcludedApps:   strings.Join(a.cfg.ExcludedApps, "\n"),
		AppChoices:     appChoices,
		AppChoice:      appChoice,
		URLs:           strings.Join(a.cfg.ExcludedURLs, "\n"),
		ProxyEnabled:   a.cfg.ProxyEnabled,
		ProxyType:      map[string]int{"http": 0, "socks5": 1}[a.cfg.ProxyType],
		ProxyHost:      a.cfg.ProxyHost,
		ProxyPort:      float64(a.cfg.ProxyPort),
		ProxyUser:      a.cfg.ProxyUsername,
		ProxyPass:      a.cfg.ProxyPassword,
		Shortcuts:      shortcuts,
		AutoUpdate:     updaterReady && updater.AutomaticChecks(),
		WritingReview:  a.cfg.WritingReviewEnabled,
	}
}

// settingsView draws the settings tab, inside the main window.
func (a *app) settingsView(c *ui.Context, pal palette) {
	form := &a.settingsForm

	ui.Scroll(c).Grow(1).Children(func() {
		ui.Column(c).Padding(12, 10).Gap(22).MaxWidth(900).AlignSelf(ui.Center).FillWidth().
			Children(func() {
				ui.Column(c).Gap(4).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Text(c, "设置").FontSize(16).FontWeight(600).TextColor(pal.text)
						ui.Text(c, "v"+appVersion()).FontSize(11).TextColor(pal.muted)
						ui.Spacer(c)
						if updaterReady && mygo.Updater.Enabled() {
							if ui.Button(c, "检查更新…").Clicked() {
								updater.CheckForUpdates()
							}
						}
					})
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

				// ─── 快捷键 ───
				section(c, pal, "快捷键", func() {
					ui.Text(c, "点一下组合键再按下新的按键；Esc 取消，Delete 恢复默认。").
						FontSize(11).TextColor(pal.muted)
					problems := shortcutProblems(form.Shortcuts)
					for i := range form.Shortcuts {
						problem := ""
						if problems != nil {
							problem = problems[i]
						}
						shortcutRow(c, pal, a, &form.Shortcuts[i], problem)
					}
				})

				// ─── 划词监控 ───
				section(c, pal, "划词监控", func() {
					row(c, pal, "启用", func() {
						ui.Switch(c, &form.Monitor)
					})
					row(c, pal, "选中文字后", func() {
						ui.Segmented(c, &form.SelectAction, "显示操作条", "直接翻译").Width(220)
					})
					row(c, pal, "轮询间隔（秒）", func() {
						ui.NumberInput(c, &form.MonitorSeconds, 0.1, 5, 0.1).Width(120)
					})
					row(c, pal, "应用列表", func() {
						ui.Segmented(c, &form.AppMode, "包含", "排除").Width(180)
					})
					row(c, pal, "运行中的应用", func() {
						if len(form.AppChoices) == 0 {
							ui.Text(c, "没有读到运行中的应用").FontSize(11).TextColor(pal.muted)
							return
						}
						ui.Select(c, &form.AppChoice, form.AppChoices).Width(220)
						if ui.Button(c, "添加应用").Clicked() && form.AppChoice != "" {
							if form.AppMode == 1 {
								form.ExcludedApps = appendUniqueLine(form.ExcludedApps, form.AppChoice)
							} else {
								form.Apps = appendUniqueLine(form.Apps, form.AppChoice)
							}
						}
					})
					if form.AppMode == 1 {
						label(c, pal, "不监控的应用（每行一个，可写名称或 Bundle ID；留空表示不排除）")
						ui.TextArea(c, &form.ExcludedApps).Height(110).FontSize(12)
					} else {
						label(c, pal, "监控的应用（每行一个，可写名称或 Bundle ID；留空表示全部）")
						ui.TextArea(c, &form.Apps).Height(110).FontSize(12)
					}
					label(c, pal, "排除的网址（每行一个，匹配网址中的片段；留空表示不排除）")
					row(c, pal, "打开的网页", func() {
						if ui.Button(c, "读取网页").Clicked() {
							a.loadBrowserPages(form)
						}
						if len(form.Pages) == 0 {
							return
						}
						labels := make([]string, len(form.Pages))
						for i, page := range form.Pages {
							labels[i] = page.Label
						}
						ui.Select(c, &form.PageChoice, labels).Width(360)
						if ui.Button(c, "添加网页").Clicked() {
							for _, page := range form.Pages {
								if page.Label == form.PageChoice {
									form.URLs = appendUniqueLine(form.URLs, page.URL)
									break
								}
							}
						}
					})
					if form.PageStatus != "" {
						ui.Text(c, form.PageStatus).FontSize(11).TextColor(pal.muted)
					}
					ui.TextArea(c, &form.URLs).Height(90).FontSize(12)
				})

				// ─── 命令行与 Skill ───
				section(c, pal, "命令行与 Skill", func() {
					row(c, pal, "记录写作纠错", func() {
						ui.Switch(c, &form.WritingReview)
					})
					ui.Text(c, "开启后，写作辅助把改对的地方存进历史，Agent 分析语法薄弱点时多一类证据。").
						FontSize(11).TextColor(pal.muted)
					a.mu.Lock()
					busy, msg := a.installBusy, a.installMsg
					a.mu.Unlock()
					row(c, pal, "安装", func() {
						if busy {
							ui.Spinner(c).Size(14, 14)
							ui.Text(c, "正在安装…").FontSize(11).TextColor(pal.muted)
							return
						}
						if ui.Button(c, "安装命令行工具与 Skill…").Clicked() {
							a.askInstallCommandLine()
						}
					})
					if msg != "" {
						ui.Text(c, msg).FontSize(11).TextColor(pal.muted).Selectable()
					}
					row(c, pal, "Skill 更新", func() {
						if busy {
							return
						}
						if ui.Button(c, "检查更新").Clicked() {
							a.checkSkillUpdates()
						}
						if ui.Button(c, "更新 Skill").Clicked() {
							a.updateSkillNow()
						}
					})
					ui.Text(c, "在终端运行 transreader --help 查看翻译、查词、历史与练习命令。").
						FontSize(11).TextColor(pal.muted)
				})

				// ─── 权限 ───
				// Windows asks no permission for either: the section is macOS's.
				if !onWindows {
					section(c, pal, "权限", func() {
						permissionRow(c, pal, a, "辅助功能（划词、写作辅助）", desktop.Accessibility)
						permissionRow(c, pal, a, "屏幕录制（截图翻译）", desktop.ScreenRecording)
					})
				}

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

				// ─── 关于与更新 ───
				section(c, pal, "关于与更新", func() {
					row(c, pal, "版本", func() {
						ui.Text(c, "TransReader "+appVersion()).FontSize(12).TextColor(pal.text)
					})
					if !updaterReady || !mygo.Updater.Enabled() {
						ui.Text(c, "当前是开发构建，不检查更新；发布版会从 GitHub Releases 自动更新。").
							FontSize(11).TextColor(pal.muted)
						return
					}
					row(c, pal, "自动检查", func() {
						ui.Switch(c, &form.AutoUpdate)
					})
					row(c, pal, "状态", func() {
						ui.Text(c, updateStatus()).FontSize(12).TextColor(pal.muted)
					})
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						if ui.Button(c, "检查更新…").Clicked() {
							updater.CheckForUpdates()
						}
						if ui.Button(c, "打开发布页").Clicked() {
							_ = mygo.Shell.OpenExternal("https://github.com/SongRunqi/transreader-mygo/releases")
						}
					})
					ui.Text(c, "发布版使用 Developer ID 签名并公证；更新包使用独立密钥签名。").
						FontSize(11).TextColor(pal.muted)
				})

				// ─── 按钮 ───
				ui.Row(c).Gap(10).Justify(ui.End).Children(func() {
					if ui.Button(c, "还原").Clicked() {
						a.stopRecording()
						a.settingsForm = a.formFromConfig()
					}
					save := ui.PrimaryButton(c, "保存").Disabled(shortcutProblems(form.Shortcuts) != nil)
					if save.Clicked() {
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
	if shortcutProblems(form.Shortcuts) != nil {
		go a.setStatus("快捷键有误，未保存")
		return
	}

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
	if form.SelectAction == 1 {
		a.cfg.SelectionAction = "auto"
		a.hideFloatBar()
	} else {
		a.cfg.SelectionAction = "bar"
	}
	if form.AppMode == 1 {
		a.cfg.AppFilterMode = "exclude"
	} else {
		a.cfg.AppFilterMode = "include"
	}
	a.cfg.IncludedApps = splitLines(form.Apps)
	a.cfg.ExcludedApps = splitLines(form.ExcludedApps)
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
	a.cfg.WritingReviewEnabled = form.WritingReview
	for _, sc := range form.Shortcuts {
		accel := strings.TrimSpace(sc.Accel)
		if accel == "" || strings.EqualFold(accel, defaultShortcuts[sc.Action]) {
			delete(a.cfg.Shortcuts, sc.Action)
		} else {
			a.cfg.Shortcuts[sc.Action] = accel
		}
	}

	if err := a.cfg.save(); err != nil {
		go a.setStatus("保存失败：" + err.Error())
		return
	}
	a.stopRecording()
	if failed := rebindShortcuts(a); len(failed) > 0 {
		go a.setStatus("设置已保存，但这些快捷键被占用：" + strings.Join(failed, "、"))
	}
	// The proxy and the provider may have changed: rebuild the client.
	if client, err := newChatClient(a.cfg); err == nil {
		a.client = client
	}
	go a.applyMonitorState()
	if updaterReady && mygo.Updater.Enabled() {
		updater.SetAutomaticChecks(form.AutoUpdate)
	}
}

// appVersion is the version mygo build linked in, or "dev" for a build
// outside it.
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	var meta struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(mygoJSON, &meta) == nil && meta.Version != "" {
		return meta.Version
	}
	return "dev"
}

// updateStatus says what the updater last found, for the settings page.
func updateStatus() string {
	if !updaterReady {
		return ""
	}
	if v := updater.AvailableVersion(); v != "" {
		return "发现新版本 v" + v
	}
	if t := updater.LastCheck(); !t.IsZero() {
		return "上次检查：" + t.Format("2006-01-02 15:04")
	}
	return "尚未检查"
}

// shortcutProblems returns what is wrong with each row's shortcut, nil when
// all of them are valid and distinct.
func shortcutProblems(list []shortcutSetting) []string {
	problems := make([]string, len(list))
	seen := map[string]int{}
	any := false
	for i, sc := range list {
		acc, ok := accelerator(strings.TrimSpace(sc.Accel))
		if !ok {
			problems[i] = "无法识别，例如 " + shortcutMods() + "+t"
			any = true
			continue
		}
		if j, ok := seen[acc]; ok {
			problems[i] = "与「" + list[j].Label + "」冲突"
			problems[j] = "与「" + list[i].Label + "」冲突"
			any = true
			continue
		}
		seen[acc] = i
	}
	if !any {
		return nil
	}
	return problems
}

// shortcutRow draws one shortcut: a box that records a new combination when
// clicked, and a button that puts the built-in one back.
func shortcutRow(c *ui.Context, pal palette, a *app, sc *shortcutSetting, problem string) {
	recording := a.recording == sc.Action
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Text(c, sc.Label).FontSize(12).TextColor(pal.text).Width(110)
		box := ui.Box(c).Height(28).Width(190).Center().Radius(6).
			Border(1, pal.border).Background(pal.bg).Cursor(ui.CursorPointer)
		if recording {
			box.Border(1, pal.primary).Background(pal.primary.Alpha(0.08))
		} else if box.Hovered() {
			box.Background(pal.tertiary)
		}
		box.Role(ui.RoleButton).Label(sc.Label + " 快捷键").
			Tooltip("点击后按下新的组合键")
		box.Children(func() {
			text := shortcutDisplay(sc.Accel)
			color := pal.text
			if recording {
				text = "按下组合键…"
				color = pal.primary
			}
			ui.Text(c, text).FontSize(12).TextColor(color)
		})
		if box.Clicked() {
			a.startRecording(sc.Action)
		}
		box.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown || a.recording != sc.Action {
				return false
			}
			if ev.Repeat {
				return true
			}
			if ev.Mods == 0 && ev.Key == ui.KeyEscape {
				a.stopRecording()
				return true
			}
			if ev.Mods == 0 && (ev.Key == ui.KeyDelete || ev.Key == ui.KeyBackspace) {
				sc.Accel = defaultShortcuts[sc.Action]
				a.stopRecording()
				return true
			}
			if accel, ok := shortcutFromEvent(ev); ok {
				sc.Accel = accel
				a.stopRecording()
			}
			return true
		})
		if recording {
			if a.focusRecorder {
				box.Focus()
				a.focusRecorder = false
			} else if box.FocusLeft() {
				a.stopRecording()
			}
		}
		if ui.Button(c, "默认").Clicked() {
			a.stopRecording()
			sc.Accel = defaultShortcuts[sc.Action]
		}
	})
	if problem != "" {
		ui.Text(c, problem).FontSize(11).TextColor(pal.orange).PaddingStart(120)
	}
}

// startRecording listens for the next key combination. The global shortcuts
// go unbound meanwhile, so that pressing an old one records it rather than
// running its action.
func (a *app) startRecording(action string) {
	if a.recording == action {
		return
	}
	a.recording = action
	a.focusRecorder = true
	if a.win != nil {
		mygo.GlobalShortcut.UnregisterAll()
	}
	a.refresh()
}

// stopRecording binds the saved shortcuts again and redraws the page.
func (a *app) stopRecording() {
	if a.recording == "" {
		return
	}
	a.recording = ""
	a.focusRecorder = false
	rebindShortcuts(a)
	a.refresh()
}

// shortcutFromEvent turns a key press into the config's spelling, as
// "option+cmd+t". A modifier on its own, or a key without one, is no
// shortcut: it would take that key from every app.
func shortcutFromEvent(ev ui.InputEvent) (string, bool) {
	key, ok := keyToken(ev.Key)
	if !ok {
		key, ok = keyToken(ev.PhysicalKey)
	}
	if !ok {
		return "", false
	}
	var mods []string
	if ev.Mods&ui.Ctrl != 0 {
		mods = append(mods, "ctrl")
	}
	if ev.Mods&ui.Alt != 0 {
		mods = append(mods, "option")
	}
	if ev.Mods&ui.Shift != 0 {
		mods = append(mods, "shift")
	}
	if ev.Mods&ui.Super != 0 {
		mods = append(mods, "cmd")
	}
	if len(mods) == 0 && !isFunctionKey(key) {
		return "", false
	}
	return strings.Join(append(mods, key), "+"), true
}

// keyToken names a key the way the config spells it.
func keyToken(k ui.Key) (string, bool) {
	switch {
	case k >= ui.KeyA && k <= ui.KeyZ:
		return string(rune('a' + (k - ui.KeyA))), true
	case k >= ui.Key0 && k <= ui.Key9:
		return string(rune('0' + (k - ui.Key0))), true
	case k >= ui.KeyF1 && k <= ui.KeyF12:
		return fmt.Sprintf("f%d", int(k-ui.KeyF1)+1), true
	}
	switch k {
	case ui.KeySpace:
		return "space", true
	case ui.KeyEnter:
		return "enter", true
	case ui.KeyTab:
		return "tab", true
	case ui.KeyBackspace:
		return "backspace", true
	case ui.KeyDelete:
		return "delete", true
	case ui.KeyInsert:
		return "insert", true
	case ui.KeyHome:
		return "home", true
	case ui.KeyEnd:
		return "end", true
	case ui.KeyPageUp:
		return "pageup", true
	case ui.KeyPageDown:
		return "pagedown", true
	case ui.KeyUp:
		return "up", true
	case ui.KeyDown:
		return "down", true
	case ui.KeyLeft:
		return "left", true
	case ui.KeyRight:
		return "right", true
	case ui.KeyMinus:
		return "-", true
	case ui.KeyEqual:
		return "=", true
	case ui.KeyComma:
		return ",", true
	case ui.KeyPeriod:
		return ".", true
	case ui.KeySlash:
		return "/", true
	case ui.KeySemicolon:
		return ";", true
	case ui.KeyQuote:
		return "'", true
	case ui.KeyBracketLeft:
		return "[", true
	case ui.KeyBracketRight:
		return "]", true
	case ui.KeyBackslash:
		return "\\", true
	case ui.KeyBackquote:
		return "`", true
	}
	return "", false
}

func isFunctionKey(key string) bool {
	return len(key) >= 2 && key[0] == 'f'
}

// shortcutSymbols maps the config's modifier names to the symbols macOS
// shows.
var shortcutSymbols = map[string]string{
	"ctrl": "⌃", "control": "⌃",
	"option": "⌥", "alt": "⌥", "opt": "⌥",
	"shift": "⇧",
	"cmd":   "⌘", "command": "⌘", "super": "⌘",
}

// shortcutWords maps them to the names Windows writes, as "Ctrl+Alt+T": its
// Windows key is the config's cmd.
var shortcutWords = map[string]string{
	"ctrl": "Ctrl", "control": "Ctrl",
	"option": "Alt", "alt": "Alt", "opt": "Alt",
	"shift": "Shift",
	"cmd":   "Win", "command": "Win", "super": "Win",
}

// shortcutDisplay writes a shortcut with the symbols macOS shows, as "⌥⌘T",
// or with the names Windows writes, as "Ctrl+Alt+T".
func shortcutDisplay(accel string) string {
	accel = strings.TrimSpace(accel)
	if accel == "" {
		return "未设置"
	}
	parts := strings.Split(accel, "+")
	key := parts[len(parts)-1]
	if len([]rune(key)) == 1 {
		key = strings.ToUpper(key)
	}
	if onWindows {
		var out []string
		for _, p := range parts[:len(parts)-1] {
			if w, ok := shortcutWords[strings.ToLower(strings.TrimSpace(p))]; ok {
				out = append(out, w)
			}
		}
		return strings.Join(append(out, key), "+")
	}
	var out strings.Builder
	for _, p := range parts[:len(parts)-1] {
		if sym, ok := shortcutSymbols[strings.ToLower(strings.TrimSpace(p))]; ok {
			out.WriteString(sym)
		}
	}
	out.WriteString(key)
	return out.String()
}

// runningAppChoices lists the apps the settings page offers to add, without
// this one.
func (a *app) runningAppChoices() []string {
	if a.desktop == nil {
		return nil
	}
	apps, err := a.desktop.RunningApps()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(apps))
	for _, app := range apps {
		if app.Name == "" || app.BundleID == "com.transreader.app" {
			continue
		}
		if app.Name == "TransReader" {
			continue
		}
		names = append(names, app.Name)
	}
	return names
}

// loadBrowserPages reads the pages open in the browsers that are running, to
// offer them for the URL exclusion list.
func (a *app) loadBrowserPages(form *settingsState) {
	form.Pages = nil
	form.PageChoice = ""
	if a.desktop == nil {
		form.PageStatus = "当前构建没有桌面模块，无法读取网页"
		return
	}
	pages, err := a.desktop.BrowserPages()
	if err != nil {
		form.PageStatus = "读取失败：" + err.Error()
		return
	}
	for _, page := range pages {
		label := page.App
		if page.Title != "" {
			label += " · " + page.Title
		}
		form.Pages = append(form.Pages, pageChoice{Label: label + " — " + page.URL, URL: page.URL})
	}
	if len(form.Pages) == 0 {
		form.PageStatus = noPagesHint()
		return
	}
	form.PageChoice = form.Pages[0].Label
	form.PageStatus = fmt.Sprintf("读到 %d 个网页", len(form.Pages))
}

// appendUniqueLine adds a line to a textarea's text unless it is already
// there.
func appendUniqueLine(text, line string) string {
	line = strings.TrimSpace(line)
	if line == "" {
		return text
	}
	for _, have := range splitLines(text) {
		if have == line {
			return text
		}
	}
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return line
	}
	return text + "\n" + line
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
