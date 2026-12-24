//go:build !windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// This file and platform_windows.go hold what differs between macOS and
// Windows in the app's own code; the rest is shared. macOS keeps what it had.

// shortcutSymbols maps the config's modifier names to the symbols macOS
// shows, written with no separator, as "⌥⌘T".
var shortcutSymbols = map[string]string{
	"ctrl": "⌃", "control": "⌃",
	"option": "⌥", "alt": "⌥", "opt": "⌥",
	"shift": "⇧",
	"cmd":   "⌘", "command": "⌘", "super": "⌘",
}

const shortcutSeparator = ""

// macShortcuts are Option+Command combinations that macOS, Finder or Safari
// already use, which a global shortcut would take from them.
var macShortcuts = map[string]string{
	"option+cmd+w":      "会关掉所有窗口（Finder 和多数应用）",
	"option+cmd+m":      "会最小化所有窗口",
	"option+cmd+h":      "会隐藏其他应用",
	"option+cmd+d":      "会显示或隐藏程序坞",
	"option+cmd+escape": "会打开强制退出",
	"option+cmd+space":  "会打开 Finder 搜索",
	"option+cmd+v":      "在 Finder 里是移动文件",
	"option+cmd+t":      "在 Finder 里是显示或隐藏工具栏",
	"option+cmd+p":      "在 Finder 里是显示或隐藏路径栏",
	"option+cmd+s":      "在 Finder 里是显示或隐藏边栏",
	"option+cmd+i":      "在 Finder 里是显示检查器",
	"option+cmd+l":      "在 Safari 里是打开下载列表",
	"option+cmd+e":      "在 Safari 里是清空缓存",
}

// systemShortcutProblem says why a combination is one the system or a common
// app already uses, or "" when it is free.
func systemShortcutProblem(accel string) string {
	want, ok := accelerator(accel)
	if !ok {
		return ""
	}
	for combo, why := range macShortcuts {
		if have, _ := accelerator(combo); have == want {
			return why + "，换一个吧"
		}
	}
	return ""
}

// hasPermissions is true where the app needs the user to grant permissions:
// macOS asks for Accessibility and Screen Recording.
const hasPermissions = true

// nativeName names the native module in the messages that say it is missing.
const nativeName = "macOS 原生模块"

// noPagesHint is what the settings page says when no browser page was read.
const noPagesHint = "没有读到网页；首次读取时请允许 TransReader 控制 Safari、Chrome 等浏览器"

// macOnly keeps a menu item that only macOS has, as granting a permission or
// installing the PopClip extension.
func macOnly(it *mygo.MenuItem) *mygo.MenuItem { return it }

// headerInsets is the room the header leaves around its tabs: the traffic
// lights sit on its left.
func headerInsets(bar ui.TitleBar) (left, right float32) {
	left = float32(78) - 8 // the web UI's 78px, less the row's own gap
	if bar.Left > left {
		left = bar.Left
	}
	return left, 10
}

// plainPanel leaves a panel as MyGo made it: macOS draws no frame around a
// transparent window.
func plainPanel(*mygo.Window) {}

// trayMenuName is where the tray's menu is, as the app's hints name it.
const trayMenuName = "菜单栏"

// pathHint says how to put dir on the PATH: a line in the shell's profile.
func pathHint(dir string) string {
	return "在 shell 配置里加：export PATH=\"" + dir + ":$PATH\""
}

// samePath compares two directories exactly, as macOS's PATH lookup does.
func samePath(a, b string) bool { return a == b }

// sameProgram reports whether a and b are the same program: the command
// line tool is a link to the app here.
func sameProgram(a, b string) bool { return sameFile(a, b) }

// cliUpdateNote is empty: the command line tool is a link to the app here,
// so it follows the app's updates by itself.
const cliUpdateNote = ""
