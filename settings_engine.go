package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
)

// ─── 翻译模式 ───

// engineLabels are the names of config.MachineEngines, in its order.
func engineLabels() []string {
	out := make([]string, len(config.MachineEngines))
	for i, e := range config.MachineEngines {
		out[i] = config.EngineName(e)
	}
	return out
}

// formMachine is the engine the page has picked.
func (f *settingsState) formMachine() string {
	return config.MachineEngines[clampIndex(f.Machine, len(config.MachineEngines))]
}

// usesMachine reports whether the page has an engine translate in the mode
// it shows.
func (f *settingsState) usesMachine() bool {
	if f.DisplayMode == 1 {
		return f.AnalyzeBy == 1
	}
	return f.TranslateBy == 0
}

func (s *setCtx) displayPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	s.card(func() {
		s.row("翻译模式", "翻译 + 解析在译文下加上句型、时态、语法树和提示；仅翻译只给译文。", func() {
			// The pill puts 翻译 + 解析 first; the form keeps 1 for it.
			sel := 1 - form.DisplayMode
			if pillSegmented(c, pal, &sel, 220, "翻译 + 解析", "仅翻译").Changed() {
				form.DisplayMode = 1 - sel
				a.commitSettings()
			}
		})
		ui.Box(c).Padding(4, 14, 14).Children(func() { displayPreview(c, pal, form.DisplayMode) })
	})

	s.group(map[bool]string{true: "翻译 + 解析", false: "仅翻译"}[form.DisplayMode == 1])
	s.card(func() {
		if form.DisplayMode == 1 {
			s.row("谁来翻译", "全部 AI：译文和解析都由 AI 生成。AI + 翻译引擎：引擎翻译，AI 只做解析。", func() {
				if pillSegmented(c, pal, &form.AnalyzeBy, 230, "全部 AI", "AI + 翻译引擎").Changed() {
					a.commitSettings()
				}
			})
		} else {
			s.row("谁来翻译", "翻译引擎更快，也不用 AI 的额度；AI 的译文更贴合上下文。", func() {
				if pillSegmented(c, pal, &form.TranslateBy, 200, "翻译引擎", "AI").Changed() {
					a.commitSettings()
				}
			})
		}
		if form.usesMachine() {
			s.row("翻译引擎", "两种模式用同一个引擎。", func() {
				if pillSegmented(c, pal, &form.Machine, 210, engineLabels()...).Changed() {
					a.commitSettings()
					if form.formMachine() == config.EngineDeepL {
						go a.refreshDeepLUsage(time.Minute)
					}
				}
			})
		}
	})
	s.engineNote()

	// The tree has nothing to open in 仅翻译, which draws none.
	s.reveal("display-tree", form.DisplayMode == 1, func() {
		s.card(func() {
			s.row("语法树默认展开", "划词结果卡里的语法树打开时就展开到第二层；关掉只显示第一层。", func() {
				if ui.Switch(c, &form.TreeExpanded).Label("语法树默认展开").Changed() {
					a.commitSettings()
				}
			})
		})
	})
}

// engineNote says what the choice on the page needs that is missing.
func (s *setCtx) engineNote() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	note := ""
	switch {
	case form.usesMachine() && form.formMachine() == config.EngineDeepL && len(form.DeepLKeys) == 0:
		note = "DeepL 要先在「翻译引擎」里添加 API Key。"
	case form.usesMachine() && form.DisplayMode == 1 && !a.cfg.AIReady():
		note = "AI 服务商还没配好，现在只显示引擎的译文；在「AI 服务商」里填好 Key 就会加上解析。"
	case !form.usesMachine() && !a.cfg.AIReady():
		note = "AI 服务商还没配好：在「AI 服务商」里填好 Key 才能翻译。"
	case form.usesMachine() && form.formMachine() != config.EngineDeepL:
		note = config.EngineName(form.formMachine()) + "翻译不用 Key，走的是它网页和浏览器用的免费接口，用得太频繁可能被暂时限制。"
	}
	if note != "" {
		ui.Text(c.Key("engine-note-"+note), note).FontSize(11.5).TextColor(pal.muted).PaddingStart(4).MarginY(-8)
	}
}

// ─── 翻译引擎 ───

func (s *setCtx) enginePage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	s.group("免 Key 的引擎")
	s.card(func() {
		for _, e := range []string{config.EngineGoogle, config.EngineBing} {
			name := config.EngineName(e)
			s.row(name+"翻译", "不用注册和 Key。不是官方 API：用得太频繁可能被暂时限制，接口也可能改。", func() {
				s.engineTestControl(e)
			})
		}
	})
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
	ui.Text(c, "DeepL 只能用 API Key 调用。按顺序使用：一个 Key 的额度用完就换下一个，全部用完才失败。以 :fx 结尾的是 Free Key。").
		FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
}

// engineTestControl is an engine's test button and what the last test found.
func (s *setCtx) engineTestControl(engine string) {
	c, pal, a := s.c, s.pal, s.a
	a.mu.Lock()
	t := a.engineTests[engine]
	a.mu.Unlock()
	switch {
	case t.busy:
		ui.Spinner(c).Size(14, 14)
	case t.done && t.ok:
		s.status(lineIconCheck, t.msg, pal.roleV)
	case t.done:
		s.status(lineIconX, t.msg, pal.orange)
	}
	if ui.Button(c.Key("test-"+engine), "测试").Disabled(t.busy).Clicked() {
		a.testEngine(engine)
	}
}

// engineTestText is what an engine test translates.
const engineTestText = "The study shows that sleep helps memory."

// testEngine translates a short sentence with an engine in the background.
func (a *app) testEngine(engine string) {
	a.mu.Lock()
	if a.engineTests == nil {
		a.engineTests = map[string]connTest{}
	}
	if a.engineTests[engine].busy {
		a.mu.Unlock()
		return
	}
	a.engineTests[engine] = connTest{busy: true}
	client, cfg := a.client, *a.cfg
	a.mu.Unlock()
	a.refresh()
	go func() {
		result := connTest{done: true}
		if client == nil {
			result.msg = "代理设置无效"
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			zh, err := client.machineTranslate(ctx, &cfg, engine, []string{engineTestText}, "")
			cancel()
			switch {
			case err != nil:
				result.msg = truncate(err.Error(), 120)
			case len(zh) == 0 || strings.TrimSpace(zh[0]) == "":
				result.msg = "没有返回译文"
			default:
				result.ok, result.msg = true, zh[0]
			}
		}
		a.mu.Lock()
		a.engineTests[engine] = result
		a.mu.Unlock()
		a.refresh()
	}()
}

// ─── 朗读 ───

// speedRates are the speeds the page offers, in percent.
var speedRates = []int{-20, 0, 20}

// speedIndex is the offered speed nearest a rate.
func speedIndex(rate int) int {
	best := 1
	for i, r := range speedRates {
		if abs(rate-r) < abs(rate-speedRates[best]) {
			best = i
		}
	}
	return best
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func clampIndex(i, n int) int {
	if i < 0 || i >= n {
		return 0
	}
	return i
}

// ttsSample is what 试听 reads.
const ttsSample = "The study shows that sleep helps memory."

func (s *setCtx) ttsPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	s.card(func() {
		s.row("朗读声音", "系统：单词用有道的真人录音，句子用系统语音。必应：都用 Edge 浏览器朗读网页的神经网络语音。", func() {
			if pillSegmented(c, pal, &form.TTS, 160, "系统", "必应").Changed() {
				a.commitSettings()
			}
		})
	})
	s.reveal("tts-bing", form.TTS == 1, func() {
		s.card(func() {
			s.row("音色", "", func() {
				labels := make([]string, len(BingVoices))
				for i, v := range BingVoices {
					labels[i] = v.Label
				}
				if ui.Select(c, &form.Voice, labels).Width(200).Label("音色").Changed() {
					a.commitSettings()
				}
			})
			s.row("语速", "", func() {
				if pillSegmented(c, pal, &form.TTSSpeed, 180, "慢", "正常", "快").Changed() {
					a.commitSettings()
				}
			})
		})
		ui.Text(c, "必应语音不用 Key，走的是 Edge 浏览器的朗读接口，不是官方 API；连不上时自动改用系统语音。").
			FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
	})
	a.mu.Lock()
	ttsErr := a.ttsError
	a.mu.Unlock()
	ui.Row(c).AlignItems(ui.Center).Gap(10).Children(func() {
		if ui.Button(c, "试听").Clicked() {
			a.pronounce(wordResult{Word: ttsSample})
		}
		if form.TTS == 1 && ttsErr != "" {
			s.status(lineIconX, "上次没用上必应语音："+truncate(ttsErr, 100), pal.orange)
		}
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
