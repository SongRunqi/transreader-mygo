//go:build windows

package main

import (
	"bytes"
	"os"
	"strings"
	"syscall"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// This file and platform_other.go hold what differs between macOS and
// Windows in the app's own code; the rest is shared.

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

// DwmSetWindowAttribute's attributes and values for plainPanel.
const (
	dwmwaWindowCornerPreference = 33
	dwmwaBorderColor            = 34
	dwmwcpDoNotRound            = 1
	dwmwaColorNone              = 0xFFFFFFFE
)

var procDwmSetWindowAttribute = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")

// plainPanel takes Windows 11's frame off a transparent panel: MyGo gives a
// panel the rounded corners of the system's own windows, and with them the
// one-pixel border Windows draws around them. The result card's panel is
// much larger than the card in it, with room for it to grow and for its
// shadow, so that border showed as the outline of an empty window around
// and below the card. The card draws its own corners, border and shadow.
// Windows 10 knows neither attribute and leaves the window as it is.
func plainPanel(w *mygo.Window) {
	if w == nil || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	hwnd := w.NativeHandle()
	if hwnd == 0 {
		return
	}
	corner := uint32(dwmwcpDoNotRound)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&corner)), 4)
	border := uint32(dwmwaColorNone)
	procDwmSetWindowAttribute.Call(hwnd, dwmwaBorderColor, uintptr(unsafe.Pointer(&border)), 4)
}

// trayMenuName is where the tray's menu is, as the app's hints name it.
const trayMenuName = "托盘图标菜单"

// pathHint says how to put dir on the PATH: the user's Path variable, as
// Windows has no shell profile to edit.
func pathHint(dir string) string {
	return "在「编辑账户的环境变量」里把 " + dir + " 加到 Path，再开一个新的终端"
}

// samePath compares two directories as Windows does: without case.
func samePath(a, b string) bool { return strings.EqualFold(a, b) }

// sameProgram reports whether a and b run the same program. The command
// line tool is a copy of the app on Windows, where a link needs special
// permission (installShim), so a copy with the same bytes counts.
func sameProgram(a, b string) bool {
	if sameFile(a, b) || samePath(a, b) {
		return true
	}
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil || ia.Size() != ib.Size() {
		return false
	}
	da, err := os.ReadFile(a)
	if err != nil {
		return false
	}
	db, err := os.ReadFile(b)
	return err == nil && bytes.Equal(da, db)
}

// cliUpdateNote tells, in the install confirmation, that the copy of the
// command line tool follows the app's updates (refreshCommandLine).
const cliUpdateNote = "Windows 上命令是应用的一份副本，应用更新后再打开时，会把已装的这份换成新版本。"
