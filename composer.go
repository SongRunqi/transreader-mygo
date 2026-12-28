package main

import (
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"transreader-go/internal/config"
)

// sourceInput marks a translation typed or pasted into the main window, and
// inputApp is the app the history records for it, which the reading page
// shows as where it was read.
const (
	sourceInput = "input"
	inputApp    = "输入"
)

// composerMaxHistory is how many typed texts Up can bring back.
const composerMaxHistory = 50

// composerState is the input at the top of the translation tab: the text being
// typed and what was sent before, which Up and Down step through.
type composerState struct {
	draft   string
	history []string // newest first
	// at is the entry of history the input shows, or -1 when it shows what
	// is being typed.
	at int
}

// composer draws the input above the results: the text, and under it the
// ways in that used to be the toolbar, the engine and the send button.
func (a *app) composer(c *ui.Context, pal palette) {
	ui.Column(c).Padding(14, 20, 4, 20).Shrink(0).Children(func() {
		ui.Column(c).MaxWidth(resultsWidth).AlignSelf(ui.Center).FillWidth().Gap(7).Children(func() {
			box := ui.Column(c).Gap(6).Padding(10, 12, 8, 12).Radius(12).
				Background(pal.tertiary).Border(1, pal.border).
				Shadow(0, 2, 8, 0, pal.shadow)
			width, _ := c.Size()
			placeholder := "输入或粘贴英文，回车翻译；一个单词会查词典"
			if textWidth(placeholder, 14) > composerInnerWidth(width)-6 {
				placeholder = "输入英文，回车翻译" // a narrow window cuts the long one off
			}
			box.Children(func() {
				in := ui.TextAreaBase(c, &a.compose.draft).Lines(1, 6).
					FontSize(14).LineHeight(1.6).TextColor(pal.text).
					Placeholder(placeholder).
					PlaceholderColor(pal.muted).
					Label("要翻译的英文").
					FillWidth().
					Bind(&a.composerInput)
				in.OnTextKey(a.composerKey)
				if in.FocusWithin() {
					box.Border(1, pal.primary.Alpha(0.6))
				}
				a.composerBar(c, pal)
			})
			composerHints(c, pal, composerInnerWidth(width), len(a.items) > 0, func() { a.clearResults() })
		})
	})
}

// composerBar is the row inside the input under the text. A narrow window
// first drops the buttons' words, keeping their icons, then moves DeepL's
// usage to a line of its own and shortens the engine switch, so nothing in
// the row wraps or runs out of the box.
func (a *app) composerBar(c *ui.Context, pal palette) {
	width, _ := c.Size()
	usage := a.deeplUsageText()
	hasSwitch := a.switchEngine() != ""
	lay := composerLayout(composerInnerWidth(width), usage, hasSwitch)

	ui.Row(c).Gap(2).AlignItems(ui.Center).Margin(0, 0, 0, -6).Children(func() {
		composerButton(c, pal, iconClipboard, "剪贴板", "把剪贴板里的文字放进输入框", lay.labels, func() {
			if text := strings.TrimSpace(mygo.Clipboard.ReadText()); text != "" {
				a.compose.draft = text
				a.compose.at = -1
			} else {
				a.announce("剪贴板里没有文字")
			}
		})
		composerButton(c, pal, lineIconCapture, "截图", "截图翻译", lay.labels, func() { a.captureTranslate() })
		ui.Spacer(c)
		if lay.usageInRow {
			a.deeplUsageChip(c, pal)
		}
		if hasSwitch {
			a.engineSwitch(c, pal, lay.shortSwitch)
		}
		ready := strings.TrimSpace(a.compose.draft) != ""
		send := ui.Row(c).Size(30, 30).Center().Radius(8).Margin(0, 0, 0, 6).Shrink(0)
		if ready {
			send.Background(pal.primary).Cursor(ui.CursorPointer)
		} else {
			send.Background(pal.muted.Alpha(0.2))
		}
		send.Children(func() {
			col := pal.muted
			if ready {
				col = ui.Hex("#FFFFFF")
			}
			ui.Icon(c, lineIconArrowUp).FontSize(15).TextColor(col)
		})
		send.Label("翻译").Tooltip("翻译（回车）")
		if send.Clicked() && ready {
			a.submitDraft(a.compose.draft)
			a.compose.draft = ""
		}
	})
	if usage != "" && !lay.usageInRow {
		ui.Row(c).Justify(ui.End).Margin(0, -4, 0, 0).Children(func() {
			a.deeplUsageChip(c, pal)
		})
	}
}

// barLayout is what the row under the input shows at a width.
type barLayout struct {
	labels      bool // the buttons' words beside their icons
	usageInRow  bool // DeepL's usage in the row, not on a line under it
	shortSwitch bool // the engine switch's short labels
}

// The widths, in DIPs, of the parts of the row under the input.
const (
	composerButtonIcon  float32 = 26  // a button with its icon alone
	composerSwitchWide  float32 = 150 // AI 模型 · DeepL
	composerSwitchShort float32 = 124 // AI · DeepL
	composerSendWidth   float32 = 36  // the send button and its margin
	composerRowSlack    float32 = 16  // the gaps, and room to spare
)

// composerInnerWidth is the room in the row under the input in a window
// width wide: the input's column less its padding and the box's.
func composerInnerWidth(width float32) float32 {
	col := width - 40
	if col > resultsWidth {
		col = resultsWidth
	}
	return col - 24 + 6
}

// composerLayout picks what the row shows in inner DIPs, giving up the
// buttons' words first, then the usage's place in the row, then the switch's
// long labels.
func composerLayout(inner float32, usage string, hasSwitch bool) barLayout {
	usageW := float32(0)
	if usage != "" {
		usageW = textWidth(usage, 12) + 18 + 16 // padding, and the spinner while it reads
	}
	need := func(l barLayout) float32 {
		w := 2*composerButtonIcon + composerSendWidth + composerRowSlack
		if l.labels {
			w += textWidth("剪贴板", 12) + textWidth("截图", 12) + 10
		}
		if l.usageInRow {
			w += usageW
		}
		if hasSwitch {
			if l.shortSwitch {
				w += composerSwitchShort
			} else {
				w += composerSwitchWide
			}
		}
		return w
	}
	for _, l := range []barLayout{
		{labels: true, usageInRow: true},
		{usageInRow: true},
		{},
	} {
		if need(l) <= inner {
			return l
		}
	}
	return barLayout{shortSwitch: true}
}

// textWidth guesses how wide s is at size: a Chinese character takes the
// font size, any other about half of it and a bit.
func textWidth(s string, size float32) float32 {
	w := float32(0)
	for _, r := range s {
		if r >= 0x2E80 {
			w += size
		} else {
			w += size * 0.6
		}
	}
	return w
}

// switchEngine is the engine the switch in the input turns on after AI: the
// one picked last, which needs a key for DeepL. "" when there is none, and the
// switch does not show.
func (a *app) switchEngine() string {
	e := a.cfg.MachineEngine
	if e == config.EngineDeepL && len(a.cfg.DeepLKeys) == 0 {
		return ""
	}
	return e
}

// engineSwitch picks what translates in the display mode in use, the same
// setting as the settings page's 谁来翻译: AI, or the engine picked last.
func (a *app) engineSwitch(c *ui.Context, pal palette, short bool) {
	engine := a.switchEngine()
	sel := 0
	if a.cfg.UsesMachine() {
		sel = 1
	}
	width, ai := composerSwitchWide, "AI 模型"
	if short {
		width, ai = composerSwitchShort, "AI"
	}
	if pillSegmented(c, pal, &sel, width, ai, config.EngineName(engine)).Shrink(0).Changed() {
		if sel == 1 {
			a.setEngine(engine)
		} else {
			a.setEngine(config.EngineAI)
		}
	}
}

// setEngine sets what translates in the display mode in use and keeps the
// choice.
func (a *app) setEngine(engine string) {
	if a.cfg.ActiveEngine() == engine {
		return
	}
	a.cfg.SetActiveEngine(engine)
	if err := a.cfg.Save(); err != nil {
		a.setStatus("保存失败：" + err.Error())
	}
	if engine == config.EngineDeepL {
		go a.refreshDeepLUsage(0)
	}
	a.refresh()
}

// composerButton is a quiet button inside the input: an icon and a word.
// Without its word, as in a narrow window, the tooltip still names it.
func composerButton(c *ui.Context, pal palette, icon *ui.SVG, label, tip string, withLabel bool, onClick func()) {
	el := ui.Row(c).Gap(5).Padding(4, 7).Radius(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Shrink(0)
	color := pal.muted
	if el.Hovered() {
		el.Background(pal.text.Alpha(0.06))
		color = pal.text
	}
	el.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(color)
		if withLabel {
			ui.Text(c, label).FontSize(12).TextColor(color).SingleLine()
		}
	})
	el.Label(label).Tooltip(tip)
	if el.Clicked() {
		onClick()
	}
}

// composerHints is the line under the input: its keys, where the results go,
// and the way to clear them.
// A narrow window leaves out where the results go, so the keys keep their
// line.
func composerHints(c *ui.Context, pal palette, inner float32, canClear bool, clear func()) {
	ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 4).Height(22).Children(func() {
		key := func(k string) {
			ui.Box(c).Padding(0, 5).Radius(4).Border(1, pal.border).Background(pal.bg).Children(func() {
				ui.Text(c, k).FontSize(10.5).TextColor(pal.muted).SingleLine()
			})
		}
		hint := func(s string) { ui.Text(c, s).FontSize(11.5).TextColor(pal.muted).SingleLine().Shrink(0) }
		key("↩")
		hint("翻译")
		key("⇧↩")
		hint("换行")
		key("↑")
		hint("上一条")
		if inner >= composerHintsFull {
			hint("· 结果会存进「阅读」")
		}
		ui.Spacer(c)
		if canClear {
			el := ui.Row(c).Padding(2, 7).Radius(6).Cursor(ui.CursorPointer)
			color := pal.muted
			if el.Hovered() {
				el.Background(pal.text.Alpha(0.06))
				color = pal.text
			}
			el.Children(func() { ui.Text(c, "清空").FontSize(12).TextColor(color) })
			el.Label("清空结果")
			if el.Clicked() {
				clear()
			}
		}
	})
}

// composerHintsFull is the room the line under the input needs to say where
// the results go as well as its keys.
const composerHintsFull float32 = 440

// composerKey takes the input's keys before it does: Enter sends, Shift+Enter
// breaks the line, Up and Down step through what was sent, Escape clears.
// An input method's keys stay its own while it composes.
func (a *app) composerKey(k ui.TextKey) bool {
	st := &a.compose
	switch {
	case k.Key == ui.KeyEnter && k.Mods == 0:
		text := k.Text()
		if strings.TrimSpace(text) == "" {
			return true
		}
		a.submitDraft(text)
		k.SetText("")
		return true
	case k.Key == ui.KeyUp && k.Mods == 0:
		text := k.Text()
		browsing := st.at >= 0 && st.at < len(st.history) && text == st.history[st.at]
		if (text != "" && !browsing) || st.at+1 >= len(st.history) {
			return false // Up moves the caret in what is being typed
		}
		st.at++
		k.SetText(st.history[st.at])
		return true
	case k.Key == ui.KeyDown && k.Mods == 0:
		if st.at < 0 || st.at >= len(st.history) || k.Text() != st.history[st.at] {
			return false
		}
		st.at--
		if st.at < 0 {
			k.SetText("")
		} else {
			k.SetText(st.history[st.at])
		}
		return true
	case k.Key == ui.KeyEscape && k.Mods == 0:
		if k.Text() == "" {
			return false
		}
		st.at = -1
		k.SetText("")
		return true
	}
	return false
}

// submitDraft translates what was typed: one word is looked up, as a selected
// word is, and anything else is translated.
func (a *app) submitDraft(text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	st := &a.compose
	st.history = rememberInput(st.history, text)
	st.at = -1
	if wordRe.MatchString(text) {
		a.startLookup(text, inputApp, "", sourceInput, false)
		return
	}
	it := a.enqueue(text, sourceInput)
	a.noteSource(it, inputApp, "")
}

// rememberInput puts text first in history, once, keeping the newest ones.
func rememberInput(history []string, text string) []string {
	out := make([]string, 0, len(history)+1)
	out = append(out, text)
	for _, h := range history {
		if h != text {
			out = append(out, h)
		}
	}
	if len(out) > composerMaxHistory {
		out = out[:composerMaxHistory]
	}
	return out
}

// clearResults empties the results list.
func (a *app) clearResults() {
	a.mu.Lock()
	a.items = nil
	a.mu.Unlock()
	a.refresh()
}

// sourceLabel says where a block came from, for the label beside its time.
func sourceLabel(it *item) string {
	label := map[string]string{
		sourceInput:   "输入",
		"selection":   "划词",
		"phrase":      "划词",
		"ocr":         "截图",
		"paste":       "剪贴板",
		"popclip":     "PopClip",
		"retranslate": "重新翻译",
		"demo":        "演示",
	}[it.Source]
	if label == "" {
		return ""
	}
	if app := it.SourceApp; app != "" && app != label {
		label += " · " + app
	}
	return label
}
