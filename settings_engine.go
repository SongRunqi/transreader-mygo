package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// ─── 翻译引擎 ───

func (s *setCtx) enginePage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	s.card(func() {
		s.row("翻译引擎", "DeepL 只负责翻译，AI 服务商只做语法分析。", func() {
			if pillSegmented(c, pal, &form.Engine, 220, "AI 模型", "DeepL").Changed() {
				a.commitSettings()
				if form.Engine == 1 {
					go a.refreshDeepLUsage(time.Minute)
				}
			}
		})
	})
	s.reveal("deepl-options", form.Engine == 1, func() {
		switch {
		case form.DisplayMode == 0:
			ui.Text(c, "「显示」选的是翻译：只用 DeepL 的译文，不请求 AI 做语法分析。").
				FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
		case !a.cfg.AIReady():
			ui.Text(c, "AI 服务商还没配好，现在只显示 DeepL 的译文；在「AI 服务商」里填好 Key 就会加上语法分析。").
				FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
		}
		ui.Row(c).AlignItems(ui.Center).Gap(8).MarginY(-8).Children(func() {
			ui.Text(c, "DeepL API Key").FontSize(11.5).FontWeight(600).TextColor(pal.muted).PaddingStart(4)
			ui.Spacer(c)
			if len(form.DeepLKeys) > 0 {
				if deeplKeys.isFetching() {
					ui.Spinner(c).Size(12, 12)
				}
				if s.iconButton(iconArrowRepeat, "刷新用量") {
					go a.refreshDeepLUsage(0)
				}
			}
		})
		s.card(func() { s.deeplKeyList() })
		ui.Text(c, "按顺序使用：一个 Key 的额度用完就换下一个，全部用完才失败。以 :fx 结尾的是 Free Key。").
			FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
	})
}

// deeplKeyList is the DeepL keys with what each has used, and a field to
// add one.
func (s *setCtx) deeplKeyList() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	views := deeplKeys.views(form.DeepLKeys)
	ui.Column(c).Padding(8).Gap(2).Children(func() {
		if len(views) == 0 {
			ui.Text(c, "还没有 Key。在 DeepL 账户的 API Keys 页面复制一个过来。").
				FontSize(12).TextColor(pal.muted).Padding(6)
		}
		removeAt := -1
		for i, v := range views {
			if s.deeplKeyRow(i, v) {
				removeAt = i
			}
		}
		if removeAt >= 0 {
			key := form.DeepLKeys[removeAt]
			form.DeepLKeys = append(form.DeepLKeys[:removeAt:removeAt], form.DeepLKeys[removeAt+1:]...)
			a.commitSettings()
			c.ToastAction("已移除 Key "+maskKey(key), "撤销", func() {
				a.settingsForm.DeepLKeys = insertUnique(a.settingsForm.DeepLKeys, removeAt, key)
				a.commitSettings()
				go a.refreshDeepLUsage(time.Minute)
			})
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 6, 2).Children(func() {
			in := ui.TextInput(c, &form.DeepLDraft).Placeholder("粘贴 DeepL API Key，回车添加").
				Grow(1).Label("添加 DeepL API Key").Password().Invalid(form.DeepLError != "")
			if in.Changed() {
				form.DeepLError = ""
			}
			if in.Submitted() {
				key := strings.TrimSpace(form.DeepLDraft)
				switch {
				case key == "":
				case strings.ContainsAny(key, " \t\n"):
					form.DeepLError = "Key 里不应有空格"
				case hasItem(form.DeepLKeys, key):
					form.DeepLError = "这个 Key 已经在列表里了"
				default:
					form.DeepLKeys = append(form.DeepLKeys, key)
					form.DeepLDraft, form.DeepLError = "", ""
					a.commitSettings()
				}
			}
		})
		if form.DeepLError != "" {
			msg := ui.Text(c.Key("deepl-error-"+form.DeepLError), form.DeepLError).FontSize(11.5).
				TextColor(pal.orange).PaddingStart(8)
			msg.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, Y: -3}})
		}
	})
}

// deeplKeyRow is one key: its last characters, its plan, what it has used
// with a bar when it has a limit, and a button removing it. It reports a
// press of the button.
func (s *setCtx) deeplKeyRow(i int, v deeplKeyView) bool {
	c, pal := s.c, s.pal
	removed := false
	r := ui.Row(c.Key("deepl-"+v.Key)).AlignItems(ui.Center).Gap(10).Padding(6, 6).Radius(7).MinHeight(44)
	r.Transition(ui.ElementTransition{
		Duration:     220 * time.Millisecond,
		ExitDuration: 180 * time.Millisecond,
		Enter:        &ui.Motion{Opacity: 0, X: -8},
		Exit:         &ui.Motion{Opacity: 0, Collapse: true},
		Position:     true,
	})
	if r.Hovered() || r.FocusWithin() {
		r.Background(pal.secondaryBtn.Alpha(0.6))
	}
	r.Children(func() {
		ui.Column(c).Grow(1).Shrink(1).Gap(4).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
				ui.Text(c, v.Mask).FontSize(12.5).TextColor(pal.text)
				plan := "Pro"
				if v.Free {
					plan = "Free"
				}
				ui.Badge(c, plan)
				if i == 0 {
					ui.Text(c, "优先").FontSize(11).TextColor(pal.muted)
				}
			})
			line := deeplKeyLine(v)
			col := pal.muted
			if v.Invalid || v.Exhausted {
				col = pal.orange
			}
			ui.Text(c, line).FontSize(11.5).TextColor(col).Lines(1, 2)
			if v.Known && !v.Unlimited && v.Limit > 0 {
				frac := float64(v.Count) / float64(v.Limit)
				if frac > 1 {
					frac = 1
				}
				bar := ui.Progress(c, frac).Height(4).Label("DeepL 用量 " + v.Mask)
				if frac >= 0.9 {
					bar.TextColor(pal.orange)
				}
			}
		})
		removed = s.iconButton(lineIconX, "移除 Key "+v.Mask)
	})
	return removed
}
