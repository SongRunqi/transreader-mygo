package main

import (
	"runtime"

	"github.com/egoist/mygo"
)

// onWindows is true in the Windows build. macOS keeps what it had: the
// shortcuts, the symbols, the permission pages and PopClip are its own.
const onWindows = runtime.GOOS == "windows"

// shortcutMods is the pair of modifiers the default shortcuts use: ⌥⌘ on
// macOS, Ctrl+Alt on Windows, where the Windows key's combinations belong to
// the system.
func shortcutMods() string {
	if onWindows {
		return "ctrl+alt"
	}
	return "option+cmd"
}

// macOnly hides a menu item on Windows: granting a macOS permission and
// installing the PopClip extension mean nothing there.
func macOnly(it *mygo.MenuItem) *mygo.MenuItem {
	if onWindows {
		it.Hidden = true
	}
	return it
}

// nativeName names the native module in the messages that say it is missing.
func nativeName() string {
	if onWindows {
		return "Windows 原生模块"
	}
	return "macOS 原生模块"
}

// noPagesHint is what the settings page says when no browser page was read.
func noPagesHint() string {
	if onWindows {
		return "没有读到网页；请先打开 Chrome、Edge 或 Firefox 的窗口（每个窗口读取当前标签页）"
	}
	return "没有读到网页；首次读取时请允许 TransReader 控制 Safari、Chrome 等浏览器"
}
