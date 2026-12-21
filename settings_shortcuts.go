package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
)

// shortcutProblems returns what is wrong with each row's shortcut, nil when
// all of them are valid and distinct.
func shortcutProblems(list []shortcutSetting) []string {
	problems := make([]string, len(list))
	seen := map[string]int{}
	any := false
	for i, sc := range list {
		if strings.TrimSpace(sc.Accel) == "" {
			continue // not set: nothing to bind, nothing to clash
		}
		acc, ok := accelerator(strings.TrimSpace(sc.Accel))
		if !ok {
			problems[i] = "无法识别，例如 " + config.ShortcutMods + "+t"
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

// shortcutRow draws one shortcut: keycaps that record a new combination when
// clicked, and a button that puts the built-in one back. A combination that
// another row uses waits under the row for the user to swap the two.
func (s *setCtx) shortcutRow(i int) {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	sc := &form.Shortcuts[i]
	recording := a.recording == sc.Action
	s.row(sc.Label, "", func() {
		// The reset button keeps its room, so the keycaps do not move as it
		// comes and goes.
		ui.Box(c).Size(26, 26).Center().Children(func() {
			def := config.DefaultShortcuts[sc.Action]
			if strings.EqualFold(strings.TrimSpace(sc.Accel), def) {
				return
			}
			holder := ui.Box(c.Key("reset-" + sc.Action))
			holder.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond,
				Enter: &ui.Motion{Opacity: 0, Scale: 0.6}, Exit: &ui.Motion{Opacity: 0, Scale: 0.6}})
			holder.Children(func() {
				tip := "恢复默认 " + shortcutDisplay(def)
				if def == "" {
					tip = "恢复默认：不设快捷键"
				}
				if s.iconButton(lineIconReset, tip) {
					a.stopRecording()
					sc.Accel = def
					form.Conflict = shortcutConflict{}
					a.commitSettings()
				}
			})
		})

		box := ui.Box(c).Height(30).MinWidth(150).Padding(0, 8).Center().Radius(7).
			Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(sc.Label + " 快捷键").
			Tooltip("点击后按下新的组合键")
		ring := pal.border
		fill := pal.bg
		switch {
		case recording:
			ring, fill = pal.primary, pal.primary.Alpha(0.07)
		case form.Conflict.Action == sc.Action:
			ring = pal.orangeBorder
		case box.Hovered():
			ring = pal.muted.Alpha(0.6)
		}
		box.Border(1, box.AnimateColor("ring", ring, ui.Animation{Duration: 150 * time.Millisecond}))
		box.Background(box.AnimateColor("fill", fill, ui.Animation{Duration: 150 * time.Millisecond}))
		if run := form.Shake[sc.Action]; run > 0 {
			x := box.Keyframes("shake", shakeFrames, ui.KeyframeOptions{Run: run})
			box.Translate(x, 0)
		}
		box.Children(func() {
			if !recording {
				keycaps(c, pal, sc.Accel)
				return
			}
			if held := modsAccel(a.recordMods); held != "" {
				ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
					keycaps(c, pal, held+"+…")
				})
				return
			}
			pulse := box.Loop("wait", 1200*time.Millisecond, ui.EaseInOut)
			ui.Text(c, "按下组合键…").FontSize(12).TextColor(pal.primary).
				Opacity(0.55 + 0.45*float32(1-2*abs32(pulse-0.5)))
		})
		if box.Clicked() {
			form.Conflict = shortcutConflict{}
			a.startRecording(sc.Action)
		}
		box.HandleInput(func(ev ui.InputEvent) bool {
			return s.recordKey(i, ev)
		})
		if recording {
			if a.focusRecorder {
				box.Focus()
				a.focusRecorder = false
			} else if box.FocusLeft() {
				a.stopRecording()
			}
		}
	})

	if form.Conflict.Action == sc.Action {
		s.conflictRow(i)
	}
	if n := form.Notice; n.Action == sc.Action && n.Text != "" {
		since := time.Since(n.At)
		if since >= 0 && since < 2400*time.Millisecond {
			c.After(2400*time.Millisecond - since)
			msg := ui.Text(c.Key("notice-"+n.Text), n.Text).FontSize(11.5).TextColor(pal.orange).
				Padding(0, 14, 10).AlignSelf(ui.End)
			msg.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond,
				Enter: &ui.Motion{Opacity: 0, Y: -3}, Exit: &ui.Motion{Opacity: 0}})
		}
	}
}

var shakeFrames = []ui.Keyframe{
	{At: 0, Value: 0},
	{At: 50 * time.Millisecond, Value: -6},
	{At: 120 * time.Millisecond, Value: 5},
	{At: 190 * time.Millisecond, Value: -3},
	{At: 260 * time.Millisecond, Value: 2},
	{At: 320 * time.Millisecond, Value: 0},
}

// recordKey takes a key press while row i records.
func (s *setCtx) recordKey(i int, ev ui.InputEvent) bool {
	a, form := s.a, s.form
	sc := &form.Shortcuts[i]
	if a.recording != sc.Action {
		return false
	}
	if ev.Kind == ui.InputKeyUp {
		a.recordMods = ev.Mods
		a.refresh()
		return true
	}
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	if ev.Repeat {
		return true
	}
	if isModifierCode(ev.Code) {
		a.recordMods = ev.Mods
		a.refresh()
		return true
	}
	if ev.Mods == 0 && ev.Key == ui.KeyEscape {
		a.stopRecording()
		return true
	}
	if ev.Mods == 0 && (ev.Key == ui.KeyDelete || ev.Key == ui.KeyBackspace) {
		a.stopRecording()
		sc.Accel = config.DefaultShortcuts[sc.Action]
		a.commitSettings()
		return true
	}
	accel, ok := shortcutFromEvent(ev)
	if !ok {
		s.reject(sc.Action, "要带上修饰键，例如 "+shortcutDisplay(config.ShortcutMods+"+t"))
		return true
	}
	if reservedShortcut(accel) {
		s.reject(sc.Action, shortcutDisplay(accel)+" 是系统常用的组合，换一个吧")
		return true
	}
	if why := systemShortcutProblem(accel); why != "" {
		s.reject(sc.Action, shortcutDisplay(accel)+" "+why)
		return true
	}
	a.stopRecording()
	if j := shortcutUser(form.Shortcuts, i, accel); j >= 0 {
		form.Conflict = shortcutConflict{Action: sc.Action, Other: form.Shortcuts[j].Action, Accel: accel}
		a.refresh()
		return true
	}
	form.Conflict = shortcutConflict{}
	sc.Accel = accel
	a.commitSettings()
	return true
}

// reject shakes the recorder and says why, and keeps recording.
func (s *setCtx) reject(action, why string) {
	s.form.Shake[action]++
	s.form.Notice = shortcutNotice{Action: action, Text: why, At: time.Now()}
	s.a.recordMods = 0
	s.a.refresh()
}

// conflictRow offers to swap the two rows' shortcuts, or to leave them.
func (s *setCtx) conflictRow(i int) {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	conflict := form.Conflict
	j := -1
	for k := range form.Shortcuts {
		if form.Shortcuts[k].Action == conflict.Other {
			j = k
		}
	}
	if j < 0 {
		form.Conflict = shortcutConflict{}
		return
	}
	row := ui.Row(c.Key("conflict-"+conflict.Action)).AlignItems(ui.Center).Gap(8).
		Padding(8, 14).Background(pal.orange.Alpha(0.08))
	row.Transition(ui.ElementTransition{Duration: 220 * time.Millisecond,
		Enter: &ui.Motion{Opacity: 0, Collapse: true}, Exit: &ui.Motion{Opacity: 0, Collapse: true}})
	row.Children(func() {
		ui.Text(c, shortcutDisplay(conflict.Accel)+" 已经给「"+form.Shortcuts[j].Label+"」用了").
			FontSize(12).TextColor(pal.orange).Grow(1)
		if ui.Button(c, "交换两者").Clicked() {
			old := form.Shortcuts[i].Accel
			form.Shortcuts[i].Accel = conflict.Accel
			form.Shortcuts[j].Accel = old
			form.Conflict = shortcutConflict{}
			a.commitSettings()
		}
		if ui.Button(c, "不改了").Clicked() {
			form.Conflict = shortcutConflict{}
		}
	})
}

// shortcutUser is the row other than skip whose shortcut is accel, or -1.
func shortcutUser(list []shortcutSetting, skip int, accel string) int {
	want, ok := accelerator(accel)
	if !ok {
		return -1
	}
	for k, sc := range list {
		if k == skip {
			continue
		}
		if have, ok := accelerator(strings.TrimSpace(sc.Accel)); ok && have == want {
			return k
		}
	}
	return -1
}

// reservedShortcuts are combinations the system or nearly every app uses:
// taking them globally would break copy, paste, quit and the like.
var reservedShortcuts = []string{
	"cmd+q", "cmd+w", "cmd+h", "cmd+m", "cmd+tab", "cmd+space",
	"cmd+c", "cmd+v", "cmd+x", "cmd+a", "cmd+z", "cmd+s",
	"ctrl+c", "ctrl+v", "ctrl+x", "ctrl+a", "ctrl+z", "ctrl+s",
	"option+tab", "option+f4", "ctrl+option+delete", "ctrl+shift+escape",
}

func reservedShortcut(accel string) bool {
	want, ok := accelerator(accel)
	if !ok {
		return false
	}
	for _, r := range reservedShortcuts {
		if have, _ := accelerator(r); have == want {
			return true
		}
	}
	return false
}

// modsAccel spells the modifiers held, as "option+cmd", or "" for none.
func modsAccel(m ui.Modifiers) string {
	var mods []string
	if m&ui.Ctrl != 0 {
		mods = append(mods, "ctrl")
	}
	if m&ui.Alt != 0 {
		mods = append(mods, "option")
	}
	if m&ui.Shift != 0 {
		mods = append(mods, "shift")
	}
	if m&ui.Super != 0 {
		mods = append(mods, "cmd")
	}
	return strings.Join(mods, "+")
}

func isModifierCode(code ui.KeyCode) bool {
	switch code {
	case ui.CodeControlLeft, ui.CodeControlRight, ui.CodeShiftLeft, ui.CodeShiftRight,
		ui.CodeAltLeft, ui.CodeAltRight, ui.CodeSuperLeft, ui.CodeSuperRight:
		return true
	}
	return false
}

func abs32(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}

// shortcutCaps splits a shortcut into the keys a keycap each shows: the
// modifiers as the system names them (shortcutSymbols), then the key.
func shortcutCaps(accel string) []string {
	accel = strings.TrimSpace(accel)
	if accel == "" {
		return nil
	}
	parts := strings.Split(accel, "+")
	var caps []string
	for _, p := range parts[:len(parts)-1] {
		if sym, ok := shortcutSymbols[strings.ToLower(strings.TrimSpace(p))]; ok {
			caps = append(caps, sym)
		}
	}
	key := parts[len(parts)-1]
	if key == "" {
		// "cmd++" splits into an empty last part.
		key = "+"
	}
	if len([]rune(key)) == 1 {
		key = strings.ToUpper(key)
	} else if isFunctionKey(key) {
		key = strings.ToUpper(key)
	} else if name, ok := keyNames[key]; ok {
		key = name
	}
	return append(caps, key)
}

var keyNames = map[string]string{
	"space": "Space", "enter": "↩", "tab": "⇥", "backspace": "⌫", "delete": "⌦",
	"insert": "Ins", "home": "Home", "end": "End", "pageup": "PgUp", "pagedown": "PgDn",
	"up": "↑", "down": "↓", "left": "←", "right": "→",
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
	a.recordMods = 0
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

// shortcutDisplay writes a shortcut the way the system does: with the
// symbols macOS shows, as "⌥⌘T", or the names Windows writes, as
// "Ctrl+Alt+T" (shortcutSymbols).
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
	var out []string
	for _, p := range parts[:len(parts)-1] {
		if sym, ok := shortcutSymbols[strings.ToLower(strings.TrimSpace(p))]; ok {
			out = append(out, sym)
		}
	}
	return strings.Join(append(out, key), shortcutSeparator)
}
