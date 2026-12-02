package main

import (
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	updaternative "github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"

	"transreader-go/modules/desktop"
)

func main() {
	setupLogging()
	// Updates are built in by mygo build, from the updates in mygo.json:
	// installed apps check GitHub releases, and this window offers them.
	mygo.Use(updaternative.Plugin)
	cfg := loadConfig()
	client, err := newChatClient(cfg)
	if err != nil {
		log.Printf("代理设置无效，改用直连：%v", err)
		client, _ = newChatClient(&Config{ProxyPort: 7890})
	}
	a := newApp(cfg)
	a.client = client
	a.store, err = openHistory()
	if err != nil {
		log.Printf("历史记录打不开：%v", err)
	}
	a.vocab = newVocab(cfg.vocabPath())
	if sys, err := desktop.NewSystem(); err == nil {
		a.desktop = sys
		a.monitor = newMonitor(a, sys)
	} else {
		log.Printf("macOS 原生模块不可用：%v", err)
	}

	mygo.App.WhenReady(func() {
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:         "TransReader",
			Width:         900,
			Height:        700,
			MinWidth:      300,
			MinHeight:     400,
			StateKey:      "main",
			TitleBarStyle: mygo.TitleBarHidden,
			// The traffic lights' centre sits at 14 from the top by default;
			// the header's is 19, so they move down six points to line up
			// with the header buttons.
			TrafficLightPosition: &mygo.Point{X: 9, Y: 12},
			BackgroundColor:      "#FAF9F7",
			Content:              ui.View(a.view),
		})

		// Quitting closes the windows: without this the window refusing to
		// close cancels the quit, and the app never stops.
		mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
			a.mu.Lock()
			a.quitting = true
			a.mu.Unlock()
		})

		// Closing the window hides it, as the Python version did: the app
		// lives in the menu bar and a translation brings the window back.
		a.win.OnClose(func(e *mygo.CloseEvent) {
			a.mu.Lock()
			quitting := a.quitting
			a.mu.Unlock()
			if quitting {
				return
			}
			e.PreventDefault()
			a.win.Hide()
		})

		a.reloadVocab()
		a.reloadHistory()
		a.reloadStats()

		// Clicking the Dock icon, or opening the app while it runs, shows the
		// window: the app lives in the menu bar with its window hidden.
		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				a.focusWindow()
			}
		})

		makeTray(a)
		a.startHTTPServer()
		mygo.App.OnOpenURL(a.handleExternalURL)
		registerShortcuts(a)
		a.applyMonitorState()
		// Ask for the accessibility permission when the monitor needs it: a
		// selection that silently does nothing is worse than a prompt.
		if a.desktop != nil && a.cfg.MonitorEnabled && !a.desktop.Trusted(desktopAccessibility) {
			log.Printf("缺少辅助功能权限：划词与写作辅助不可用")
			a.setStatus("缺少辅助功能权限，点「去授权」按引导开启")
			a.focusWindow()
			a.showPermissionGuide(desktopAccessibility)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

// registerShortcuts binds the global shortcuts from the config.
func registerShortcuts(a *app) {
	bind := func(action string, fn func()) {
		acc, ok := accelerator(a.cfg.shortcut(action))
		if !ok {
			log.Printf("快捷键 %q 无法识别，跳过 %s", a.cfg.shortcut(action), action)
			return
		}
		if err := mygo.GlobalShortcut.Register(acc, fn); err != nil {
			log.Printf("快捷键 %s (%s) 注册失败：%v", action, acc, err)
		}
	}
	bind("capture_translate", a.captureTranslate)
	bind("enhance_translate", a.writingAssist)
	bind("paste_translate", a.translateClipboard)
	bind("toggle_window", a.toggleWindow)
	bind("toggle_pin", func() { a.setPinned(!a.pinned) })
	bind("toggle_monitor", a.toggleMonitor)
}

// accelerator converts the config's "ctrl+option+shift+cmd+t" into the form
// MyGo's GlobalShortcut expects.
func accelerator(s string) (string, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	if len(parts) == 0 {
		return "", false
	}
	var mods []string
	key := parts[len(parts)-1]
	for _, p := range parts[:len(parts)-1] {
		switch strings.TrimSpace(p) {
		case "cmd", "command", "super":
			mods = append(mods, "Cmd")
		case "ctrl", "control":
			mods = append(mods, "Ctrl")
		case "option", "alt", "opt":
			mods = append(mods, "Alt")
		case "shift":
			mods = append(mods, "Shift")
		case "hyper":
			// Hyper is Ctrl+Option+Shift+Cmd in the Python version.
			mods = append(mods, "Ctrl", "Alt", "Shift", "Cmd")
		case "":
		default:
			return "", false
		}
	}
	if key == "" {
		return "", false
	}
	return strings.Join(append(mods, strings.ToUpper(key)), "+"), true
}

// makeTray adds the menu bar icon and its menu.
func makeTray(a *app) {
	monitorItem := &mygo.MenuItem{
		ID:      "monitor",
		Label:   "划词监控",
		Type:    mygo.MenuItemCheckbox,
		Checked: a.cfg.MonitorEnabled,
		Click: func(item *mygo.MenuItem, _ *mygo.Window) {
			a.toggleMonitor()
		},
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示窗口", Accelerator: acceleratorOr(a.cfg.shortcut("toggle_window")), Click: func(*mygo.MenuItem, *mygo.Window) { a.focusWindow() }},
		mygo.Separator(),
		{Label: "截取翻译", Accelerator: acceleratorOr(a.cfg.shortcut("capture_translate")), Click: func(*mygo.MenuItem, *mygo.Window) { a.captureTranslate() }},
		{Label: "写作辅助", Accelerator: acceleratorOr(a.cfg.shortcut("enhance_translate")), Click: func(*mygo.MenuItem, *mygo.Window) { a.writingAssist() }},
		{Label: "翻译剪贴板", Accelerator: acceleratorOr(a.cfg.shortcut("paste_translate")), Click: func(*mygo.MenuItem, *mygo.Window) { a.translateClipboard() }},
		mygo.Separator(),
		monitorItem,
		mygo.Separator(),
		{Label: "设置…", Accelerator: "Cmd+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.showSettings() }},
		updater.MenuItem(),
		{Label: "授权辅助功能…", Click: func(*mygo.MenuItem, *mygo.Window) { a.showPermissionGuide(desktopAccessibility) }},
		{Label: "演示流式效果", Click: func(*mygo.MenuItem, *mygo.Window) { a.startDemo() }},
		{Label: "切换主题", Click: func(*mygo.MenuItem, *mygo.Window) { a.cycleTheme() }},
		{Label: "安装 PopClip 扩展", Click: func(*mygo.MenuItem, *mygo.Window) { a.installPopClip() }},
		mygo.Separator(),
		{Label: "清空结果", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.mu.Lock()
			a.items = nil
			a.mu.Unlock()
			a.refresh()
		}},
		mygo.Separator(),
		{Role: mygo.RoleQuit, Label: "退出 TransReader"},
	})
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:             "main",
		Icon:           trayIconBytes(),
		IconIsTemplate: true,
		ToolTip:        "TransReader",
		Menu:           menu,
	})
	if err != nil {
		log.Printf("菜单栏图标创建失败：%v", err)
	}
	_ = tray
}

func acceleratorOr(s string) string {
	if acc, ok := accelerator(s); ok {
		return acc
	}
	return ""
}
