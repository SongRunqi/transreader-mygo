//go:build !windows

package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// This file and platform_windows.go hold what differs between macOS and
// Windows in the app's own code; the rest is shared. macOS keeps what it had.

// shortcutMods is the pair of modifiers the default shortcuts use.
const shortcutMods = "option+cmd"

// shortcutSymbols maps the config's modifier names to the symbols macOS
// shows, written with no separator, as "⌥⌘T".
var shortcutSymbols = map[string]string{
	"ctrl": "⌃", "control": "⌃",
	"option": "⌥", "alt": "⌥", "opt": "⌥",
	"shift": "⇧",
	"cmd":   "⌘", "command": "⌘", "super": "⌘",
}

const shortcutSeparator = ""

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
