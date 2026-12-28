package main

import (
	"log"
	"os"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	updaternative "github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
	"transreader-go/modules/desktop"
)

// updaterReady reports that the updater plugin is part of this build. The
// view tests build it without main, so they leave it false.
var updaterReady bool

func main() {
	// A subcommand runs headless, without a window, tray or global shortcuts:
	// the same binary is the command line tool the skill calls.
	if len(os.Args) > 1 {
		attachConsole()
	}
	if handled, code := runCLI(os.Args[1:]); handled {
		os.Exit(code)
	}
	runGUI()
}

func runGUI() {
	setupLogging()
	// The command line tool is a copy of the app on Windows: bring it up to
	// this version, as an update leaves it the old one.
	go refreshCommandLine()
	// Updates are built in by mygo build, from the updates in mygo.json:
	// installed apps check GitHub releases, and this window offers them.
	mygo.Use(updaternative.Plugin)
	updaterReady = true
	cfg := config.Load()
	client, err := newChatClient(cfg)
	if err != nil {
		log.Printf("代理设置无效，改用直连：%v", err)
		client, _ = newChatClient(&config.Config{ProxyPort: 7890})
	}
	a := newApp(cfg)
	a.client = client
	// DeepL's usage shows in the window: redraw it when a key's changes.
	deeplKeys.onChange = a.refresh
	if cfg.AnyDeepL() {
		go a.refreshDeepLUsage(0)
	}
	if updaterReady {
		// The settings page shows when a check found a version: redraw it
		// when the updater's state changes in the background.
		updater.OnChange(a.refresh)
	}
	a.store, err = openHistory()
	if err != nil {
		log.Printf("历史记录打不开：%v", err)
	}
	a.vocab = newVocab(cfg.VocabPath())
	if sys, err := desktop.NewSystem(); err == nil {
		a.desktop = sys
		a.monitor = newMonitor(a, sys)
		// On macOS the native module saves and puts back the pasteboard
		// itself, every type of every item, and only when its own copy or
		// paste is still what the clipboard holds; elsewhere the app does.
		if runtime.GOOS != "darwin" {
			a.clipKeeper = keepSystemClipboard
		}
	} else {
		log.Printf("%s不可用：%v", nativeName, err)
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
			// Windows draws its window buttons in the header, as tall as it.
			TitleBarHeight:  int(headerHeight),
			BackgroundColor: "#FAF9F7",
			Content:         ui.View(a.view),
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
			// A recorder that lost the keyboard with the window leaves the
			// global shortcuts unbound: bind them again before hiding.
			a.stopRecording()
			e.PreventDefault()
			a.win.Hide()
		})
		// Clicking another window ends the recording too, rather than leaving
		// every global shortcut unbound while the app is in the background.
		a.win.OnBlur(a.stopRecording)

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
		// The pointer watch looks after the bar and the card whether or not
		// monitoring is on: a capture or PopClip opens the card too.
		if a.monitor != nil {
			a.monitor.watch()
		}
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

// registerShortcuts binds the global shortcuts from the config. It returns
// the labels of the ones that could not be bound, as another app may hold
// them.
func registerShortcuts(a *app) []string {
	var failed []string
	bind := func(action string, fn func()) {
		if strings.TrimSpace(a.cfg.Shortcut(action)) == "" {
			return // the reader has not given it one
		}
		acc, ok := accelerator(a.cfg.Shortcut(action))
		if !ok {
			log.Printf("快捷键 %q 无法识别，跳过 %s", a.cfg.Shortcut(action), action)
			failed = append(failed, shortcutLabel(action))
			return
		}
		if err := mygo.GlobalShortcut.Register(acc, fn); err != nil {
			log.Printf("快捷键 %s (%s) 注册失败：%v", action, acc, err)
			failed = append(failed, shortcutLabel(action))
		}
	}
	bind("capture_translate", a.captureTranslate)
	bind("enhance_translate", a.writingAssist)
	bind("paste_translate", a.translateClipboard)
	bind("open_input", a.openInput)
	bind("toggle_window", a.toggleWindow)
	bind("toggle_pin", a.togglePin)
	bind("toggle_monitor", a.toggleMonitor)
	return failed
}

// rebindShortcuts replaces the global shortcuts with the ones in the config,
// after the settings page changed them.
func rebindShortcuts(a *app) []string {
	if a.win == nil {
		return nil
	}
	mygo.GlobalShortcut.UnregisterAll()
	return registerShortcuts(a)
}

// shortcutLabel is the settings page's name for an action.
func shortcutLabel(action string) string {
	for _, sc := range config.ShortcutSettings {
		if sc.Action == action {
			return sc.Label
		}
	}
	return action
}

// accelerator converts the config's "ctrl+option+shift+cmd+t" into the form
// MyGo's GlobalShortcut expects. The modifiers come out in one order, so that
// two spellings of the same combination compare equal.
func accelerator(s string) (string, bool) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	if len(parts) == 0 {
		return "", false
	}
	var ctrl, alt, shift, cmd bool
	for _, p := range parts[:len(parts)-1] {
		switch strings.TrimSpace(p) {
		case "cmd", "command", "super":
			cmd = true
		case "ctrl", "control":
			ctrl = true
		case "option", "alt", "opt":
			alt = true
		case "shift":
			shift = true
		case "hyper":
			// Hyper is Ctrl+Option+Shift+Cmd in the Python version.
			ctrl, alt, shift, cmd = true, true, true, true
		case "":
			return "", false
		default:
			return "", false
		}
	}
	key := strings.TrimSpace(parts[len(parts)-1])
	if !shortcutKeyName(key) {
		return "", false
	}
	var mods []string
	if ctrl {
		mods = append(mods, "Ctrl")
	}
	if alt {
		mods = append(mods, "Alt")
	}
	if shift {
		mods = append(mods, "Shift")
	}
	if cmd {
		mods = append(mods, "Cmd")
	}
	return strings.Join(append(mods, strings.ToUpper(key)), "+"), true
}

// shortcutKeyName reports whether key is one GlobalShortcut knows by name,
// as "t", "," or "f5".
func shortcutKeyName(key string) bool {
	if key == "" {
		return false
	}
	if len([]rune(key)) == 1 {
		return true
	}
	switch key {
	case "plus", "space", "tab", "capslock", "numlock", "scrolllock",
		"backspace", "delete", "del", "insert", "ins", "return", "enter",
		"up", "down", "left", "right", "home", "end", "pageup", "pagedown",
		"escape", "esc", "volumeup", "volumedown", "volumemute",
		"medianexttrack", "mediaprevioustrack", "mediastop", "mediaplaypause",
		"printscreen", "numdec", "numadd", "numsub", "nummult", "numdiv":
		return true
	}
	if strings.HasPrefix(key, "f") {
		if n, err := strconv.Atoi(key[1:]); err == nil && n >= 1 && n <= 24 && strconv.Itoa(n) == key[1:] {
			return true
		}
	}
	if strings.HasPrefix(key, "num") && len(key) == 4 && key[3] >= '0' && key[3] <= '9' {
		return true
	}
	return false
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
		{Label: "显示窗口", Accelerator: acceleratorOr(a.cfg.Shortcut("toggle_window")), Click: func(*mygo.MenuItem, *mygo.Window) { a.focusWindow() }},
		mygo.Separator(),
		{Label: "截取翻译", Accelerator: acceleratorOr(a.cfg.Shortcut("capture_translate")), Click: func(*mygo.MenuItem, *mygo.Window) { a.captureTranslate() }},
		{Label: "写作辅助", Accelerator: acceleratorOr(a.cfg.Shortcut("enhance_translate")), Click: func(*mygo.MenuItem, *mygo.Window) { a.writingAssist() }},
		{Label: "翻译剪贴板", Accelerator: acceleratorOr(a.cfg.Shortcut("paste_translate")), Click: func(*mygo.MenuItem, *mygo.Window) { a.translateClipboard() }},
		{Label: "查询", Accelerator: acceleratorOr(a.cfg.Shortcut("open_input")), Click: func(*mygo.MenuItem, *mygo.Window) { a.openInput() }},
		mygo.Separator(),
		monitorItem,
		mygo.Separator(),
		{Label: "设置…", Accelerator: "CmdOrCtrl+,", Click: func(*mygo.MenuItem, *mygo.Window) { a.showSettings() }},
		updater.MenuItem(),
		macOnly(&mygo.MenuItem{Label: "授权辅助功能…", Click: func(*mygo.MenuItem, *mygo.Window) { a.showPermissionGuide(desktopAccessibility) }}),
		{Label: "演示流式效果", Click: func(*mygo.MenuItem, *mygo.Window) { a.startDemo() }},
		{Label: "切换主题", Click: func(*mygo.MenuItem, *mygo.Window) { a.cycleTheme() }},
		macOnly(&mygo.MenuItem{Label: "安装 PopClip 扩展", Click: func(*mygo.MenuItem, *mygo.Window) { a.installPopClip() }}),
		{Label: "安装命令行工具与 Skill…", Click: func(*mygo.MenuItem, *mygo.Window) { a.askInstallCommandLine() }},
		{Label: "检查 Skill 更新…", Click: func(*mygo.MenuItem, *mygo.Window) { a.checkSkillUpdates() }},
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
