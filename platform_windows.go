//go:build windows

package main

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// This file and platform_other.go hold what differs between macOS and
// Windows in the app's own code; the rest is shared.

// shortcutMods are the modifiers the default shortcuts use: the Windows key's
// combinations belong to the system, and Ctrl+Alt alone is AltGr on many
// keyboards, which types characters such as € and @.
const shortcutMods = "ctrl+shift+alt"

// oldShortcutMods are the modifiers earlier versions' defaults used.
const oldShortcutMods = "ctrl+alt"

// shortcutSymbols maps the config's modifier names to the names Windows
// writes, joined by "+", as "Ctrl+Alt+T". The config's cmd is the Windows key.
var shortcutSymbols = map[string]string{
	"ctrl": "Ctrl", "control": "Ctrl",
	"option": "Alt", "alt": "Alt", "opt": "Alt",
	"shift": "Shift",
	"cmd":   "Win", "command": "Win", "super": "Win",
}

const shortcutSeparator = "+"

// systemShortcutProblem says why a combination is one the system or the
// keyboard already uses, or "" when it is free. Ctrl+Alt with a letter or a
// digit is AltGr on many keyboards, which types characters such as € and @:
// taken globally, those characters could no longer be typed.
func systemShortcutProblem(accel string) string {
	acc, ok := accelerator(accel)
	if !ok {
		return ""
	}
	if rest, found := strings.CutPrefix(acc, "Ctrl+Alt+"); found && len([]rune(rest)) == 1 {
		return "在很多键盘上等于 AltGr，会挡住 €、@ 这类字符，换一个吧"
	}
	return ""
}

// hasPermissions is false: Windows asks no permission to read the selection,
// type or capture the screen.
const hasPermissions = false

// nativeName names the native module in the messages that say it is missing.
const nativeName = "Windows 原生模块"

// noPagesHint is what the settings page says when no browser page was read:
// the address bar of each window is all there is to read.
const noPagesHint = "没有读到网页；请先打开 Chrome、Edge 或 Firefox 的窗口（每个窗口读取当前标签页）"

// macOnly hides a menu item that only macOS has.
func macOnly(it *mygo.MenuItem) *mygo.MenuItem {
	it.Hidden = true
	return it
}

// headerInsets is the room the header leaves around its tabs: nothing on the
// left, and the window buttons on the right.
func headerInsets(bar ui.TitleBar) (left, right float32) {
	return max(bar.Left, 10), 10 + bar.Right
}
