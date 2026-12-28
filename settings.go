package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
	"transreader-go/modules/desktop"
)

// settingsState is what the settings page edits. Every change is written
// back to the config as it is made (commitSettings); text is written when
// the field loses the focus or Enter is pressed.
type settingsState struct {
	Section string // the sidebar item shown
	Query   string // the sidebar's search

	Provider  string
	Providers []string
	APIKey    string
	ShowKey   bool
	Model     string // the custom model; empty uses the provider's default
	Format    int    // 0 OpenAI-compatible, 1 Anthropic
	BaseURL   string // the address the reader gave; empty uses the built-in one

	// AnalyzeBy is who translates in 翻译 + 解析: 0 the model alone, 1 an
	// engine with the model analysing. TranslateBy is who translates in 仅翻
	// 译: 0 an engine, 1 the model. Machine is the engine, an index into
	// config.MachineEngines.
	AnalyzeBy   int
	TranslateBy int
	Machine     int
	DeepLKeys   []string
	DeepLDraft  string
	DeepLError  string

	DisplayMode int // 0 仅翻译, 1 翻译 + 解析
	// TreeExpanded opens the result card's grammar tree to its second level.
	TreeExpanded bool

	Monitor      bool
	AppMode      int // 0 include, 1 exclude
	SelectAction int // 0 the selection bar, 1 the result card at once
	Apps         []string
	ExcludedApps []string
	AppChoices   []string
	AppPicker    bool
	AppQuery     string
	URLs         []string
	URLDraft     string
	URLError     string
	Pages        []pageChoice
	PagePicker   bool
	PageStatus   string

	ProxyEnabled   bool
	ProxyType      int // 0 http, 1 socks5
	ProxyHost      string
	ProxyPort      float64
	ProxyPortText  string
	ProxyPortError string
	ProxyAuth      bool
	ProxyUser      string
	ProxyPass      string

	Shortcuts []shortcutSetting
	Conflict  shortcutConflict
	Notice    shortcutNotice
	Shake     map[string]uint64

	AutoUpdate    bool
	WritingReview bool

	TTS      int    // 0 the system voice, 1 Bing's
	Voice    string // the Bing voice's label
	TTSSpeed int    // 0 slow, 1 normal, 2 fast

	// SavedAt is when a change was last written, for the "已生效" mark.
	SavedAt time.Time
}

// shortcutSetting is one row of the settings page's shortcut list.
type shortcutSetting struct {
	Action string
	Label  string
	Accel  string
}

// shortcutConflict is a combination just recorded for Action that Other
// already uses, waiting for the user to swap the two or keep things as
// they were.
type shortcutConflict struct {
	Action string
	Other  string
	Accel  string
}

// shortcutNotice says why a key press was not taken as a shortcut.
type shortcutNotice struct {
	Action string
	Text   string
	At     time.Time
}

// pageChoice is a page open in a browser, offered to add to the excluded
// URLs.
type pageChoice struct {
	Label string
	URL   string
}

// connTest is the outcome of the settings page's connection test.
type connTest struct {
	busy bool
	done bool
	ok   bool
	msg  string
}

// settingsSection is one item of the settings sidebar. Words are what the
// sidebar's search looks through: the labels of the section's rows.
type settingsSection struct {
	ID    string
	Title string
	Note  string
	Icon  *ui.SVG
	Words []string
}

func (a *app) settingsSections() []settingsSection {
	shortcutWords := []string{"快捷键"}
	for _, sc := range config.ShortcutSettings {
		shortcutWords = append(shortcutWords, sc.Label)
	}
	list := []settingsSection{
		{"provider", "AI 服务商", "翻译用哪家的模型，以及它的 API Key。", lineIconSparkle,
			[]string{"服务商", "接口格式", "接口地址", "API Key", "模型", "测试连接", "DeepSeek", "MiniMax", "GLM", "Kimi", "Anthropic", "Claude", "OpenAI", "自定义"}},
		{"display", "翻译模式", "翻译 + 解析，还是仅翻译；各自选 AI 或翻译引擎来翻译。", lineIconCard,
			[]string{"翻译模式", "翻译 + 解析", "仅翻译", "谁来翻译", "翻译引擎", "谷歌", "必应", "DeepL", "只看译文", "语法分析", "语法树默认展开", "划词结果卡"}},
		{"engine", "翻译引擎", "谷歌和必应不用 Key；DeepL 要填自己的 API Key。", lineIconTranslate,
			[]string{"翻译引擎", "谷歌", "必应", "测试", "DeepL", "DeepL API Key", "用量", "余额", "额度"}},
		{"tts", "朗读", "朗读单词和句子用的声音。", lineIconSpeaker,
			[]string{"朗读", "发音", "语音", "TTS", "必应", "音色", "语速", "试听", "系统语音"}},
		{"shortcuts", "快捷键", "在任何应用里都能用的全局快捷键。", lineIconKeyboard, shortcutWords},
		{"monitor", "划词", "在别的应用里选中文字时，TransReader 怎么接手。", lineIconCursor,
			[]string{"划词监控", "选中文字后", "应用范围", "应用", "网址", "排除"}},
		{"cli", "命令行与 Skill", "在终端和 Agent 里用 TransReader。", lineIconTerminal,
			[]string{"记录写作纠错", "命令行工具", "Skill"}},
	}
	if hasPermissions {
		list = append(list, settingsSection{"permissions", "权限", "划词和截图翻译需要的系统权限。", lineIconShield,
			[]string{"权限", "辅助功能", "屏幕录制"}})
	}
	return append(list,
		settingsSection{"proxy", "网络代理", "连不上服务商时，经代理访问。", lineIconGlobe,
			[]string{"使用代理", "代理类型", "地址", "端口", "用户名", "密码", "HTTP", "SOCKS5"}},
		settingsSection{"about", "关于", "版本与更新。", lineIconInfo,
			[]string{"版本", "自动检查更新", "检查更新", "发布页"}},
	)
}

// showSettings brings the settings tab up in the main window.
func (a *app) showSettings() {
	a.stopRecording()
	a.settingsForm = a.formFromConfig()
	a.tab = tabSettings
	if a.cfg.AnyDeepL() {
		go a.refreshDeepLUsage(time.Minute)
	}
	a.focusWindow()
	a.refresh()
}

func (a *app) formFromConfig() settingsState {
	keys := make([]string, 0, len(config.Providers))
	for _, id := range config.ProviderOrder {
		keys = append(keys, config.Providers[id].Name)
	}
	format := 0
	if a.cfg.APIFormat() == config.FormatAnthropic {
		format = 1
	}
	analyzeBy := 0
	if a.cfg.Engine != config.EngineAI {
		analyzeBy = 1
	}
	translateBy := 0
	if a.cfg.TranslateOnlyEngine == config.EngineAI {
		translateBy = 1
	}
	machine := 0
	for i, e := range config.MachineEngines {
		if e == a.cfg.MachineEngine {
			machine = i
		}
	}
	tts := 0
	if a.cfg.BingTTS() {
		tts = 1
	}
	display := 0
	if !a.cfg.TranslateOnly() {
		display = 1
	}
	appMode := 0
	if a.cfg.AppsExcluded() {
		appMode = 1
	}
	selectAction := 0
	if !a.cfg.SelectionBarEnabled() {
		selectAction = 1
	}
	shortcuts := make([]shortcutSetting, 0, len(config.ShortcutSettings))
	for _, sc := range config.ShortcutSettings {
		shortcuts = append(shortcuts, shortcutSetting{
			Action: sc.Action,
			Label:  sc.Label,
			Accel:  a.cfg.Shortcut(sc.Action),
		})
	}
	portText := ""
	if a.cfg.ProxyPort > 0 {
		portText = strconv.Itoa(a.cfg.ProxyPort)
	}
	return settingsState{
		Section:       "provider",
		Provider:      a.cfg.ProviderInfo().Name,
		Providers:     keys,
		APIKey:        a.cfg.APIKey(),
		Model:         a.cfg.CustomModels[a.cfg.ProviderName()],
		Format:        format,
		BaseURL:       a.cfg.BaseURLs[a.cfg.ProviderName()],
		AnalyzeBy:     analyzeBy,
		TranslateBy:   translateBy,
		Machine:       machine,
		DeepLKeys:     append([]string(nil), a.cfg.DeepLKeys...),
		DisplayMode:   display,
		TreeExpanded:  a.cfg.CardTreeExpanded,
		Monitor:       a.cfg.MonitorEnabled,
		AppMode:       appMode,
		SelectAction:  selectAction,
		Apps:          append([]string(nil), a.cfg.IncludedApps...),
		ExcludedApps:  append([]string(nil), a.cfg.ExcludedApps...),
		AppChoices:    a.runningAppChoices(),
		URLs:          append([]string(nil), a.cfg.ExcludedURLs...),
		ProxyEnabled:  a.cfg.ProxyEnabled,
		ProxyType:     map[string]int{"http": 0, "socks5": 1}[a.cfg.ProxyType],
		ProxyHost:     a.cfg.ProxyHost,
		ProxyPort:     float64(a.cfg.ProxyPort),
		ProxyPortText: portText,
		ProxyAuth:     a.cfg.ProxyUsername != "" || a.cfg.ProxyPassword != "",
		ProxyUser:     a.cfg.ProxyUsername,
		ProxyPass:     a.cfg.ProxyPassword,
		Shortcuts:     shortcuts,
		Shake:         map[string]uint64{},
		AutoUpdate:    updaterReady && updater.AutomaticChecks(),
		WritingReview: a.cfg.WritingReviewEnabled,
		TTS:           tts,
		Voice:         voiceLabel(a.cfg.Voice()),
		TTSSpeed:      speedIndex(a.cfg.TTSRate),
	}
}

// commitSettings writes the page's state to the config at once and marks
// the page as saved.
func (a *app) commitSettings() {
	a.applySettings(a.settingsForm)
	a.settingsForm.SavedAt = time.Now()
	a.refresh()
}

// settingsView draws the settings tab: a sidebar of sections on the left,
// the chosen section on the right.
func (a *app) settingsView(c *ui.Context, pal palette) {
	form := &a.settingsForm
	if form.Section == "" {
		form.Section = "provider"
	}
	if form.Shake == nil {
		form.Shake = map[string]uint64{}
	}
	s := &setCtx{c: c, pal: pal, a: a, form: form}
	sections := a.settingsSections()

	// A search that finds nothing in the section shown moves to the first
	// section where it finds something.
	if q := strings.TrimSpace(form.Query); q != "" && s.count(sections, form.Section) == 0 {
		for _, sec := range sections {
			if s.countWords(sec.Words) > 0 {
				form.Section = sec.ID
				break
			}
		}
	}

	ui.Row(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
		ui.Column(c).Width(212).Gap(8).Padding(12, 10).
			Background(pal.tertiary).BorderEndWidth(1).BorderColor(pal.border).
			Children(func() {
				ui.SearchField(c, &form.Query).Placeholder("搜索设置").Label("搜索设置")
				ui.Sidebar(c, &form.Section, func() {
					for _, sec := range sections {
						item := ui.SidebarItem(c, sec.ID, sec.Icon, sec.Title)
						if strings.TrimSpace(form.Query) == "" {
							continue
						}
						if n := s.countWords(sec.Words); n > 0 {
							item.Children(func() { ui.Badge(c, strconv.Itoa(n)) })
						} else {
							item.Opacity(0.45)
						}
					}
				}).Grow(1).FillWidth().Background(ui.Color{}).Padding(2, 0)
			})

		ui.Scroll(c.Key("settings-scroll-" + form.Section)).Grow(1).Children(func() {
			page := ui.Column(c.Key("settings-page-"+form.Section)).
				Padding(22, 28, 28).Gap(18).MaxWidth(680).FillWidth().AlignSelf(ui.Center)
			page.Transition(ui.ElementTransition{
				Duration: 200 * time.Millisecond,
				Enter:    &ui.Motion{Opacity: 0, Y: 8},
			})
			page.Children(func() {
				for _, sec := range sections {
					if sec.ID == form.Section {
						s.header(sec)
						break
					}
				}
				switch form.Section {
				case "provider":
					s.providerPage()
				case "engine":
					s.enginePage()
				case "display":
					s.displayPage()
				case "tts":
					s.ttsPage()
				case "shortcuts":
					s.shortcutsPage()
				case "monitor":
					s.monitorPage()
				case "cli":
					s.cliPage()
				case "permissions":
					s.permissionsPage()
				case "proxy":
					s.proxyPage()
				case "about":
					s.aboutPage()
				}
			})
		})
	})
}

// setCtx carries what every part of the settings page draws with.
type setCtx struct {
	c    *ui.Context
	pal  palette
	a    *app
	form *settingsState
}

// hit reports whether the search matches label.
func (s *setCtx) hit(label string) bool {
	q := strings.ToLower(strings.TrimSpace(s.form.Query))
	return q != "" && strings.Contains(strings.ToLower(label), q)
}

func (s *setCtx) countWords(words []string) int {
	n := 0
	for _, w := range words {
		if s.hit(w) {
			n++
		}
	}
	return n
}

func (s *setCtx) count(sections []settingsSection, id string) int {
	for _, sec := range sections {
		if sec.ID == id {
			return s.countWords(sec.Words)
		}
	}
	return 0
}

// header is the section's title, its line of explanation, and the mark
// that shows for a moment after a change is written.
func (s *setCtx) header(sec settingsSection) {
	c, pal := s.c, s.pal
	ui.Row(c).AlignItems(ui.Start).Gap(12).Children(func() {
		ui.Column(c).Grow(1).Gap(4).Children(func() {
			ui.Text(c, sec.Title).FontSize(20).FontWeight(600).TextColor(pal.text)
			ui.Text(c, sec.Note).FontSize(12).TextColor(pal.muted)
		})
		s.savedMark()
	})
}

const savedMarkFor = 1600 * time.Millisecond

func (s *setCtx) savedMark() {
	c, pal := s.c, s.pal
	at := s.form.SavedAt
	if at.IsZero() {
		return
	}
	since := time.Since(at)
	if since < 0 || since >= savedMarkFor {
		return
	}
	c.After(savedMarkFor - since)
	mark := ui.Row(c.Key(at.UnixNano())).AlignItems(ui.Center).Gap(4).Padding(3, 9).Radius(999).
		Background(pal.roleV.Alpha(0.12))
	mark.Transition(ui.ElementTransition{
		Duration: 200 * time.Millisecond,
		Enter:    &ui.Motion{Opacity: 0, Y: -4, Scale: 0.92},
		Exit:     &ui.Motion{Opacity: 0},
	})
	mark.Children(func() {
		ui.Icon(c, lineIconCheck).FontSize(12).TextColor(pal.roleV)
		ui.Text(c, "已生效").FontSize(11.5).FontWeight(500).TextColor(pal.roleV)
	})
}

// ─── AI 服务商 ───

func (s *setCtx) providerPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	id := providerID(form.Provider)
	s.card(func() {
		s.row("服务商", "", func() {
			if ui.Select(c, &form.Provider, form.Providers).Width(200).Changed() {
				id := providerID(form.Provider)
				form.APIKey = a.cfg.APIKeys[id]
				form.Model = a.cfg.CustomModels[id]
				form.BaseURL = a.cfg.BaseURLs[id]
				form.Format = 0
				if a.cfg.FormatFor(id) == config.FormatAnthropic {
					form.Format = 1
				}
				form.ShowKey = false
				a.resetConnTest()
				a.commitSettings()
			}
		})
		s.row("接口格式", "Anthropic 格式走 /v1/messages，OpenAI 格式走 /chat/completions。", func() {
			if pillSegmented(c, pal, &form.Format, 220, "OpenAI 兼容", "Anthropic").Changed() {
				a.resetConnTest()
				a.commitSettings()
			}
		})
		format := config.FormatOpenAI
		if form.Format == 1 {
			format = config.FormatAnthropic
		}
		def := config.DefaultBaseURL(id, format)
		desc, placeholder := "留空就用服务商的默认地址。", def
		if def == "" {
			desc, placeholder = "这家服务商没有内置这种格式的地址，需要自己填。", "https://…"
		}
		s.row("接口地址", desc, func() {
			in := ui.TextInput(c, &form.BaseURL).Placeholder(placeholder).Width(230).Label("接口地址")
			if in.Changed() {
				a.resetConnTest()
			}
			if in.FocusLeft() || in.Submitted() {
				form.BaseURL = strings.TrimSpace(form.BaseURL)
				a.commitSettings()
			}
		})
		s.row("API Key", "只存在这台电脑的配置文件里。", func() {
			in := ui.TextInput(c, &form.APIKey).Placeholder("sk-…").Width(230).Label("API Key")
			if !form.ShowKey {
				in.Password()
			}
			if in.Changed() {
				a.resetConnTest()
			}
			if in.FocusLeft() || in.Submitted() {
				a.commitSettings()
			}
			icon, tip := lineIconEye, "显示 API Key"
			if form.ShowKey {
				icon, tip = lineIconEyeOff, "隐藏 API Key"
			}
			if s.iconButton(icon, tip) {
				form.ShowKey = !form.ShowKey
			}
		})
		model := config.Providers[id].Model
		modelDesc, modelHint := "留空就用服务商推荐的模型。", "默认 "+model
		if model == "" {
			modelDesc, modelHint = "这家服务商需要填模型名。", "模型名"
		}
		s.row("模型", modelDesc, func() {
			in := ui.TextInput(c, &form.Model).Placeholder(modelHint).Width(230).Label("模型")
			if in.FocusLeft() || in.Submitted() {
				form.Model = strings.TrimSpace(form.Model)
				a.commitSettings()
			}
		})
		s.row("测试连接", "用现在的服务商、接口、Key 和代理发一次请求。", func() {
			s.connTestControl()
		})
	})
}

// resetConnTest forgets the last connection test, which no longer says
// anything about settings that changed.
func (a *app) resetConnTest() {
	a.mu.Lock()
	a.settingsTest = connTest{}
	a.mu.Unlock()
}

// connTestControl is the test button and what the last test found.
func (s *setCtx) connTestControl() {
	c, pal, a := s.c, s.pal, s.a
	a.mu.Lock()
	t := a.settingsTest
	a.mu.Unlock()
	switch {
	case t.busy:
		ui.Spinner(c).Size(14, 14)
		ui.Text(c, "正在连接…").FontSize(12).TextColor(pal.muted)
	case t.done && t.ok:
		s.status(lineIconCheck, "连接正常", pal.roleV)
	case t.done:
		s.status(lineIconX, t.msg, pal.orange)
	}
	if ui.Button(c, "测试").Disabled(t.busy).Clicked() {
		a.commitSettings()
		a.testConnection()
	}
}

func (s *setCtx) status(icon *ui.SVG, text string, color ui.Color) {
	c := s.c
	row := ui.Row(c.Key(text)).AlignItems(ui.Center).Gap(4).Shrink(1).MaxWidth(240)
	row.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, X: 6}})
	row.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(color)
		ui.Text(c, text).FontSize(12).TextColor(color).Lines(1, 2)
	})
}

// testConnection sends one short request with the saved settings, in the
// background.
func (a *app) testConnection() {
	a.mu.Lock()
	if a.settingsTest.busy {
		a.mu.Unlock()
		return
	}
	a.settingsTest = connTest{busy: true}
	cfg := *a.cfg
	id := cfg.ProviderName()
	cfg.APIKeys = map[string]string{id: a.cfg.APIKey()}
	cfg.CustomModels = map[string]string{}
	if m, ok := a.cfg.CustomModels[id]; ok {
		cfg.CustomModels[id] = m
	}
	cfg.APIFormats = map[string]string{id: a.cfg.APIFormat()}
	cfg.BaseURLs = map[string]string{id: a.cfg.BaseURLs[id]}
	a.mu.Unlock()
	a.refresh()

	go func() {
		result := runConnectionTest(&cfg)
		a.mu.Lock()
		a.settingsTest = result
		a.mu.Unlock()
		a.refresh()
	}()
}

func runConnectionTest(cfg *config.Config) connTest {
	if strings.TrimSpace(cfg.APIKey()) == "" {
		return connTest{done: true, msg: "还没填 API Key"}
	}
	if strings.TrimSpace(cfg.BaseURL()) == "" {
		return connTest{done: true, msg: "还没填接口地址"}
	}
	if cfg.Model() == "" {
		return connTest{done: true, msg: "还没填模型"}
	}
	client, err := newChatClient(cfg)
	if err != nil {
		return connTest{done: true, msg: err.Error()}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	answered := false
	err = client.stream(ctx, cfg, "Reply with OK.", "ping", 0, func(string) {
		answered = true
		cancel()
	})
	switch {
	case answered || err == nil:
		return connTest{done: true, ok: true}
	case errors.Is(err, context.DeadlineExceeded):
		return connTest{done: true, msg: "20 秒内没有回应"}
	default:
		return connTest{done: true, msg: truncate(err.Error(), 120)}
	}
}

func providerID(name string) string {
	for id, p := range config.Providers {
		if p.Name == name {
			return id
		}
	}
	return "deepseek"
}

// displayPreview is a small card in the mode chosen, which fades into the
// other when the mode changes: 翻译 is the sentence and its translation, 分析
// the same with the tags and the start of the tree under it, as a card draws
// them.
func displayPreview(c *ui.Context, pal palette, mode int) {
	frame := ui.Box(c).Height(124).Radius(8).Background(pal.bg).Border(1, pal.border).Clip()
	frame.Children(func() {
		body := ui.Column(c.Key(mode)).Absolute().Fill().Padding(12, 14).Gap(8)
		body.Transition(ui.ElementTransition{
			Duration: 240 * time.Millisecond,
			Enter:    &ui.Motion{Opacity: 0, Y: 4},
			Exit:     &ui.Motion{Opacity: 0, Y: -4},
		})
		body.Children(func() {
			ui.Text(c, "The study shows that sleep helps memory.").FontSize(13).TextColor(pal.text)
			ui.Text(c, "研究表明，睡眠有助于记忆。").FontSize(12.5).TextColor(pal.muted)
			if mode == 0 {
				return
			}
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				previewTag(c, pal, "主谓宾", pal.muted)
				previewTag(c, pal, "一般现在时", pal.tense)
			})
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				chip(c, "The study", "主", pal.roleS)
				chip(c, "shows", "谓", pal.roleV)
				chip(c, "that sleep helps memory", "宾从", pal.roleO)
			})
		})
	})
}

// chip is a piece of the preview's tree: its text in its role's colour, the
// role beside it.
func chip(c *ui.Context, text, role string, color ui.Color) {
	ui.Row(c).Gap(3).AlignItems(ui.Center).Padding(2, 6).Radius(5).Background(color.Alpha(0.12)).Children(func() {
		ui.Text(c, role).FontSize(10).TextColor(color)
		ui.Text(c, text).FontSize(12).TextColor(color)
	})
}

// previewTag is one of the preview's structure and tense pills.
func previewTag(c *ui.Context, pal palette, text string, color ui.Color) {
	ui.Text(c, text).FontSize(10.5).TextColor(color).Padding(1, 8).Radius(4).Background(pal.secondaryBtn)
}

// ─── 快捷键 ───

func (s *setCtx) shortcutsPage() {
	c, pal := s.c, s.pal
	s.card(func() {
		for i := range s.form.Shortcuts {
			s.shortcutRow(i)
		}
	})
	ui.Text(c, "点一下组合键，再按下新的；Esc 取消，Delete 恢复默认。置顶和划词开关默认不设，"+trayMenuName+"里也能切换。").
		FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
}

// ─── 划词 ───

func (s *setCtx) monitorPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	s.card(func() {
		s.row("划词监控", "在别的应用里选中英文时自动接手。", func() {
			if ui.Switch(c, &form.Monitor).Label("划词监控").Changed() {
				a.commitSettings()
			}
		})
	})
	s.reveal("monitor-options", form.Monitor, func() {
		s.card(func() {
			s.row("选中文字后", "很长的一段总是先显示操作条。", func() {
				if pillSegmented(c, pal, &form.SelectAction, 220, "显示操作条", "直接出结果").Changed() {
					a.commitSettings()
				}
			})
		})
		s.card(func() {
			s.row("应用范围", "", func() {
				if pillSegmented(c, pal, &form.AppMode, 240, "只在这些应用", "除了这些应用").Changed() {
					form.AppPicker = false
					a.commitSettings()
				}
			})
			s.appList()
		})
		s.group("排除的网址")
		s.card(func() { s.urlList() })
	})
}

// appList is the list of apps the monitor watches or skips, with a picker
// of the running apps.
func (s *setCtx) appList() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	mode := form.AppMode
	list := form.appList(mode)
	empty := "列表为空时，所有应用都能划词。"
	if mode == 1 {
		empty = "列表为空时，不排除任何应用。"
	}
	ui.Column(c).Padding(4, 8, 8).Gap(2).Children(func() {
		if len(*list) == 0 {
			ui.Text(c, empty).FontSize(12).TextColor(pal.muted).Padding(6)
		}
		removeAt := -1
		for i, name := range *list {
			if s.listRow(name, func() { appAvatar(c, pal, name) }, "移除 "+name) {
				removeAt = i
			}
		}
		if removeAt >= 0 {
			name := (*list)[removeAt]
			*list = append((*list)[:removeAt:removeAt], (*list)[removeAt+1:]...)
			a.commitSettings()
			c.ToastAction("已移除「"+name+"」", "撤销", func() {
				l := a.settingsForm.appList(mode)
				*l = insertUnique(*l, removeAt, name)
				a.commitSettings()
			})
		}
		add := s.addButton("添加应用…")
		if add.Clicked() {
			form.AppQuery = ""
			form.AppChoices = a.runningAppChoices()
			form.AppPicker = true
		}
		ui.Popover(c, add, &form.AppPicker, func() { s.appPicker(list) })
	})
}

func (f *settingsState) appList(mode int) *[]string {
	if mode == 1 {
		return &f.ExcludedApps
	}
	return &f.Apps
}

// appPicker lists the running apps not yet in the list, and offers what
// was typed when it names none of them.
func (s *setCtx) appPicker(list *[]string) {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	ui.Column(c).Width(260).Gap(6).Padding(6).Children(func() {
		ui.SearchField(c, &form.AppQuery).Placeholder("搜索或输入应用名").Label("搜索应用").AutoFocus()
		q := strings.TrimSpace(form.AppQuery)
		ui.Scroll(c).MaxHeight(240).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				shown, exact := 0, false
				for _, name := range form.AppChoices {
					if hasItem(*list, name) {
						continue
					}
					if q != "" && !strings.Contains(strings.ToLower(name), strings.ToLower(q)) {
						continue
					}
					if strings.EqualFold(name, q) {
						exact = true
					}
					shown++
					if s.pickRow(name, func() { appAvatar(c, pal, name) }, "") {
						*list = append(*list, name)
						form.AppPicker = false
						a.commitSettings()
					}
				}
				if q != "" && !exact && !hasItem(*list, q) {
					plus := func() { ui.Icon(c, lineIconPlus).FontSize(13).TextColor(pal.primary) }
					if s.pickRow("添加「"+q+"」", plus, "可以写应用名称或 Bundle ID") {
						*list = append(*list, q)
						form.AppPicker = false
						a.commitSettings()
					}
					shown++
				}
				if shown == 0 {
					msg := "没有读到运行中的应用，可以直接输入名称"
					if len(form.AppChoices) > 0 {
						msg = "运行中的应用都在列表里了"
					}
					ui.Text(c, msg).FontSize(12).TextColor(pal.muted).Padding(8)
				}
			})
		})
	})
}

// urlList is the list of URL fragments the monitor skips, with a field to
// add one and a picker of the pages open in browsers.
func (s *setCtx) urlList() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	ui.Column(c).Padding(8).Gap(2).Children(func() {
		if len(form.URLs) == 0 {
			ui.Text(c, "在这些网址里不划词，比如在线文档或网银。").FontSize(12).TextColor(pal.muted).Padding(6)
		}
		removeAt := -1
		for i, u := range form.URLs {
			icon := func() { ui.Icon(c, lineIconGlobe).FontSize(13).TextColor(pal.muted) }
			if s.listRow(u, icon, "移除 "+u) {
				removeAt = i
			}
		}
		if removeAt >= 0 {
			u := form.URLs[removeAt]
			form.URLs = append(form.URLs[:removeAt:removeAt], form.URLs[removeAt+1:]...)
			a.commitSettings()
			c.ToastAction("已移除「"+u+"」", "撤销", func() {
				a.settingsForm.URLs = insertUnique(a.settingsForm.URLs, removeAt, u)
				a.commitSettings()
			})
		}
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 6, 2).Children(func() {
			in := ui.TextInput(c, &form.URLDraft).Placeholder("输入网址或其中一段，回车添加").
				Grow(1).Label("添加网址").Invalid(form.URLError != "")
			if in.Changed() {
				form.URLError = ""
			}
			if in.Submitted() {
				if frag, err := urlFragment(form.URLDraft); err != nil {
					form.URLError = err.Error()
				} else if hasItem(form.URLs, frag) {
					form.URLError = "已经在列表里了"
				} else {
					form.URLs = append(form.URLs, frag)
					form.URLDraft, form.URLError = "", ""
					a.commitSettings()
				}
			}
			pages := ui.Button(c, "从打开的网页…")
			if pages.Clicked() {
				a.loadBrowserPages(form)
				form.PagePicker = true
			}
			ui.Popover(c, pages, &form.PagePicker, func() { s.pagePicker() })
		})
		if form.URLError != "" {
			msg := ui.Text(c.Key("url-error-"+form.URLError), form.URLError).FontSize(11.5).
				TextColor(pal.orange).PaddingStart(8)
			msg.Transition(ui.ElementTransition{Duration: 200 * time.Millisecond, Enter: &ui.Motion{Opacity: 0, Y: -3}})
		}
	})
}

func (s *setCtx) pagePicker() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	ui.Column(c).Width(340).Gap(4).Padding(6).Children(func() {
		if form.PageStatus != "" {
			ui.Text(c, form.PageStatus).FontSize(11.5).TextColor(pal.muted).Padding(4, 6)
		}
		ui.Scroll(c).MaxHeight(260).Children(func() {
			ui.Column(c).Gap(1).Children(func() {
				for _, page := range form.Pages {
					frag, err := urlFragment(page.URL)
					if err != nil || hasItem(form.URLs, frag) {
						continue
					}
					icon := func() { ui.Icon(c, lineIconGlobe).FontSize(13).TextColor(pal.muted) }
					if s.pickRow(page.Label, icon, frag) {
						form.URLs = append(form.URLs, frag)
						form.PagePicker = false
						a.commitSettings()
					}
				}
			})
		})
	})
}

// urlFragment cleans a URL typed or picked for the exclusion list: the
// scheme and a final slash go, as the monitor matches a part of the URL.
func urlFragment(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("先输入网址")
	}
	if strings.ContainsAny(s, " \t") {
		return "", errors.New("网址里不能有空格")
	}
	lower := strings.ToLower(s)
	for _, scheme := range []string{"https://", "http://"} {
		if strings.HasPrefix(lower, scheme) {
			s = s[len(scheme):]
			break
		}
	}
	s = strings.TrimRight(s, "/")
	if s == "" {
		return "", errors.New("先输入网址")
	}
	return s, nil
}

// ─── 命令行与 Skill ───

func (s *setCtx) cliPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	a.mu.Lock()
	busy, msg := a.installBusy, a.installMsg
	a.mu.Unlock()
	s.card(func() {
		s.row("命令行工具", "安装 transreader 命令和 Agent 用的 Skill。", func() {
			if busy {
				ui.Spinner(c).Size(14, 14)
				ui.Text(c, "正在安装…").FontSize(12).TextColor(pal.muted)
				return
			}
			if ui.Button(c, "安装…").Clicked() {
				a.askInstallCommandLine()
			}
		})
		if msg != "" {
			ui.Text(c, msg).FontSize(11.5).TextColor(pal.muted).Selectable().Padding(0, 14, 12)
		}
		s.row("Skill", "Agent 用来查词、翻译和练习的说明。", func() {
			if busy {
				return
			}
			if ui.Button(c, "检查更新").Clicked() {
				a.checkSkillUpdates()
			}
			if ui.Button(c, "更新").Clicked() {
				a.updateSkillNow()
			}
		})
	})
	s.card(func() {
		s.row("记录写作纠错", "写作辅助把改对的地方存进历史，Agent 分析语法弱点时多一类证据。", func() {
			if ui.Switch(c, &form.WritingReview).Label("记录写作纠错").Changed() {
				a.commitSettings()
			}
		})
	})
	ui.Row(c).Gap(6).AlignItems(ui.Center).PaddingStart(4).Children(func() {
		ui.Text(c, "在终端运行").FontSize(11.5).TextColor(pal.muted)
		ui.Text(c, "transreader --help").FontSize(11.5).Font(fontMono).TextColor(pal.text).
			Padding(1, 6).Radius(4).Background(pal.secondaryBtn).Selectable()
		ui.Text(c, "查看全部命令").FontSize(11.5).TextColor(pal.muted)
	})
}

const fontMono = `ui-monospace, "SF Mono", Menlo, Consolas, monospace`

// ─── 权限 ───

func (s *setCtx) permissionsPage() {
	s.card(func() {
		s.permissionRow("辅助功能", "划词和写作辅助要读选中的文字。", desktop.Accessibility)
		s.permissionRow("屏幕录制", "截图翻译要读屏幕上的文字。", desktop.ScreenRecording)
	})
}

func (s *setCtx) permissionRow(title, desc string, p desktop.Permission) {
	c, pal, a := s.c, s.pal, s.a
	granted := a.desktop != nil && a.desktop.Trusted(p)
	s.row(title, desc, func() {
		if granted {
			ui.Row(c).AlignItems(ui.Center).Gap(5).Padding(3, 9).Radius(999).
				Background(pal.roleV.Alpha(0.12)).Children(func() {
				ui.Box(c).Size(6, 6).Radius(3).Background(pal.roleV)
				ui.Text(c, "已授权").FontSize(11.5).FontWeight(500).TextColor(pal.roleV)
			})
			return
		}
		if ui.Button(c, "去授权").Clicked() && a.desktop != nil {
			a.showPermissionGuide(p)
		}
	})
}

// ─── 网络代理 ───

func (s *setCtx) proxyPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	s.card(func() {
		s.row("使用代理", "", func() {
			if ui.Switch(c, &form.ProxyEnabled).Label("使用代理").Changed() {
				a.commitSettings()
			}
		})
	})
	s.reveal("proxy-options", form.ProxyEnabled, func() {
		s.card(func() {
			s.row("代理类型", "", func() {
				if pillSegmented(c, pal, &form.ProxyType, 180, "HTTP", "SOCKS5").Changed() {
					a.commitSettings()
				}
			})
			s.row("地址", "可以直接粘贴完整的代理网址。", func() {
				in := ui.TextInput(c, &form.ProxyHost).Placeholder("127.0.0.1").Width(170).Label("代理地址")
				if in.Changed() && strings.Contains(form.ProxyHost, "://") {
					if form.fillProxyURL(form.ProxyHost) {
						a.commitSettings()
					}
				}
				if in.FocusLeft() || in.Submitted() {
					form.ProxyHost = strings.TrimSpace(form.ProxyHost)
					a.commitSettings()
				}
				ui.Text(c, ":").FontSize(13).TextColor(pal.muted)
				port := ui.TextInput(c, &form.ProxyPortText).Placeholder("7890").Width(70).Label("端口").
					Invalid(form.ProxyPortError != "")
				if port.Changed() {
					form.ProxyPortError = ""
				}
				if port.FocusLeft() || port.Submitted() {
					if n, err := proxyPort(form.ProxyPortText); err != nil {
						form.ProxyPortError = err.Error()
					} else {
						form.ProxyPort = float64(n)
						a.commitSettings()
					}
				}
			})
			if form.ProxyPortError != "" {
				ui.Text(c, form.ProxyPortError).FontSize(11.5).TextColor(pal.orange).Padding(0, 14, 10)
			}
			s.row("需要认证", "代理要求用户名和密码时打开。", func() {
				if ui.Switch(c, &form.ProxyAuth).Label("需要认证").Changed() && !form.ProxyAuth {
					form.ProxyUser, form.ProxyPass = "", ""
					a.commitSettings()
				}
			})
			s.reveal("proxy-auth", form.ProxyAuth, func() {
				s.row("用户名", "", func() {
					in := ui.TextInput(c, &form.ProxyUser).Width(200).Label("代理用户名")
					if in.FocusLeft() || in.Submitted() {
						a.commitSettings()
					}
				})
				s.row("密码", "", func() {
					in := ui.TextInput(c, &form.ProxyPass).Width(200).Password().Label("代理密码")
					if in.FocusLeft() || in.Submitted() {
						a.commitSettings()
					}
				})
			})
			s.row("测试连接", "经这个代理连一次服务商。", func() { s.connTestControl() })
		})
	})
}

// fillProxyURL splits a pasted proxy URL, as socks5://user:pass@host:1080,
// into the page's fields. It reports whether it could.
func (f *settingsState) fillProxyURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		f.ProxyType = 0
	case "socks5", "socks5h", "socks":
		f.ProxyType = 1
	default:
		return false
	}
	f.ProxyHost = u.Hostname()
	if p := u.Port(); p != "" {
		if n, err := proxyPort(p); err == nil {
			f.ProxyPort, f.ProxyPortText, f.ProxyPortError = float64(n), p, ""
		}
	}
	if u.User != nil {
		f.ProxyAuth = true
		f.ProxyUser = u.User.Username()
		f.ProxyPass, _ = u.User.Password()
	}
	return true
}

func proxyPort(s string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return 0, errors.New("端口是 1 到 65535 之间的数字")
	}
	return n, nil
}

// ─── 关于 ───

func (s *setCtx) aboutPage() {
	c, pal, a, form := s.c, s.pal, s.a, s.form
	ready := updaterReady && mygo.Updater.Enabled()
	s.card(func() {
		s.row("版本", "", func() {
			ui.Text(c, "TransReader "+appVersion()).FontSize(12.5).TextColor(pal.text).Selectable()
		})
		if !ready {
			ui.Text(c, "当前是开发构建，不检查更新；发布版会从 GitHub Releases 自动更新。").
				FontSize(11.5).TextColor(pal.muted).Padding(0, 14, 12)
			return
		}
		s.row("自动检查更新", updateStatus(), func() {
			if ui.Switch(c, &form.AutoUpdate).Label("自动检查更新").Changed() {
				a.commitSettings()
			}
		})
		s.row("检查更新", "", func() {
			ui.Link(c, "打开发布页", "https://github.com/SongRunqi/transreader-mygo/releases").FontSize(12)
			if ui.Button(c, "检查更新…").Clicked() {
				updater.CheckForUpdates()
			}
		})
	})
	if ready {
		ui.Text(c, "发布版经过签名与公证；更新包使用独立密钥签名。").
			FontSize(11.5).TextColor(pal.muted).PaddingStart(4)
	}
}

// ─── 写回配置 ───

// applySettings writes the form back into the config, and redoes what
// depends on the parts that changed.
func (a *app) applySettings(form settingsState) {
	oldProxy, _ := a.cfg.ProxyURL()
	oldProvider, oldKey, oldModel := a.cfg.ProviderName(), a.cfg.APIKey(), a.cfg.Model()
	oldShortcuts := map[string]string{}
	for _, sc := range config.ShortcutSettings {
		oldShortcuts[sc.Action] = a.cfg.Shortcut(sc.Action)
	}

	oldDeepL := strings.Join(a.cfg.DeepLKeys, "\n")
	a.cfg.Provider = providerID(form.Provider)
	id := a.cfg.ProviderName()
	a.cfg.APIKeys[id] = strings.TrimSpace(form.APIKey)
	if m := strings.TrimSpace(form.Model); m != "" {
		a.cfg.CustomModels[id] = m
	} else {
		delete(a.cfg.CustomModels, id)
	}
	format := config.FormatOpenAI
	if form.Format == 1 {
		format = config.FormatAnthropic
	}
	if format == config.Providers[id].Format {
		delete(a.cfg.APIFormats, id)
	} else {
		a.cfg.APIFormats[id] = format
	}
	if u := strings.TrimSpace(form.BaseURL); u != "" {
		a.cfg.BaseURLs[id] = u
	} else {
		delete(a.cfg.BaseURLs, id)
	}
	machine := config.MachineEngines[0]
	if form.Machine >= 0 && form.Machine < len(config.MachineEngines) {
		machine = config.MachineEngines[form.Machine]
	}
	a.cfg.MachineEngine = machine
	if form.AnalyzeBy == 1 {
		a.cfg.Engine = machine
	} else {
		a.cfg.Engine = config.EngineAI
	}
	if form.TranslateBy == 1 {
		a.cfg.TranslateOnlyEngine = config.EngineAI
	} else {
		a.cfg.TranslateOnlyEngine = machine
	}
	if form.TTS == 1 {
		a.cfg.TTS = config.TTSBing
	} else {
		a.cfg.TTS = config.TTSSystem
	}
	a.cfg.TTSVoice = voiceByLabel(form.Voice)
	a.cfg.TTSRate = speedRates[clampIndex(form.TTSSpeed, len(speedRates))]
	a.cfg.DeepLKeys = config.CleanKeys(form.DeepLKeys)
	if form.DisplayMode == 1 {
		a.cfg.DisplayMode = config.DisplayAnalyze
	} else {
		a.cfg.DisplayMode = config.DisplayTranslate
	}
	a.cfg.CardTreeExpanded = form.TreeExpanded
	a.cfg.MonitorEnabled = form.Monitor
	if form.SelectAction == 1 {
		if a.cfg.SelectionAction != "auto" {
			a.hideFloatBar()
		}
		a.cfg.SelectionAction = "auto"
	} else {
		a.cfg.SelectionAction = "bar"
	}
	if form.AppMode == 1 {
		a.cfg.AppFilterMode = "exclude"
	} else {
		a.cfg.AppFilterMode = "include"
	}
	a.cfg.IncludedApps = cleanList(form.Apps)
	a.cfg.ExcludedApps = cleanList(form.ExcludedApps)
	a.cfg.ExcludedURLs = cleanList(form.URLs)
	a.cfg.ProxyEnabled = form.ProxyEnabled
	if form.ProxyType == 1 {
		a.cfg.ProxyType = "socks5"
	} else {
		a.cfg.ProxyType = "http"
	}
	a.cfg.ProxyHost = strings.TrimSpace(form.ProxyHost)
	a.cfg.ProxyPort = int(form.ProxyPort)
	a.cfg.ProxyUsername = form.ProxyUser
	a.cfg.ProxyPassword = form.ProxyPass
	a.cfg.WritingReviewEnabled = form.WritingReview
	// A shortcut that is not valid, or clashes with another, keeps what the
	// config had; the rest are written.
	problems := shortcutProblems(form.Shortcuts)
	for i, sc := range form.Shortcuts {
		if problems != nil && problems[i] != "" {
			continue
		}
		accel := strings.TrimSpace(sc.Accel)
		if accel == "" || strings.EqualFold(accel, config.DefaultShortcuts[sc.Action]) {
			delete(a.cfg.Shortcuts, sc.Action)
		} else {
			a.cfg.Shortcuts[sc.Action] = accel
		}
	}

	if err := a.cfg.Save(); err != nil {
		go a.setStatus("保存失败：" + err.Error())
		return
	}
	shortcutsChanged := false
	for _, sc := range config.ShortcutSettings {
		if a.cfg.Shortcut(sc.Action) != oldShortcuts[sc.Action] {
			shortcutsChanged = true
		}
	}
	if a.recording != "" {
		a.stopRecording()
	} else if shortcutsChanged {
		if failed := rebindShortcuts(a); len(failed) > 0 {
			go a.setStatus("这些快捷键被别的应用占用：" + strings.Join(failed, "、"))
		}
	}
	// The proxy and the provider may have changed: rebuild the client.
	newProxy, _ := a.cfg.ProxyURL()
	if newProxy != oldProxy || a.cfg.ProviderName() != oldProvider ||
		a.cfg.APIKey() != oldKey || a.cfg.Model() != oldModel || a.client == nil {
		if client, err := newChatClient(a.cfg); err == nil {
			a.client = client
		}
	}
	if a.cfg.AnyDeepL() && strings.Join(a.cfg.DeepLKeys, "\n") != oldDeepL {
		go a.refreshDeepLUsage(time.Minute)
	}
	go a.applyMonitorState()
	if updaterReady && mygo.Updater.Enabled() {
		updater.SetAutomaticChecks(form.AutoUpdate)
	}
}

// appVersion is the version mygo build linked in, or "dev" for a build
// outside it.
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	var meta struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(mygoJSON, &meta) == nil && meta.Version != "" {
		return meta.Version
	}
	return "dev"
}

// updateStatus says what the updater last found, for the settings page.
func updateStatus() string {
	if !updaterReady {
		return ""
	}
	if v := updater.AvailableVersion(); v != "" {
		return "发现新版本 v" + v
	}
	if t := updater.LastCheck(); !t.IsZero() {
		return "上次检查：" + t.Format("2006-01-02 15:04")
	}
	return "尚未检查"
}

// runningAppChoices lists the apps the settings page offers to add, without
// this one.
func (a *app) runningAppChoices() []string {
	if a.desktop == nil {
		return nil
	}
	apps, err := a.desktop.RunningApps()
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(apps))
	for _, app := range apps {
		if app.Name == "" || app.BundleID == "com.transreader.app" {
			continue
		}
		if app.Name == "TransReader" {
			continue
		}
		names = append(names, app.Name)
	}
	return names
}

// loadBrowserPages reads the pages open in the browsers that are running, to
// offer them for the URL exclusion list.
func (a *app) loadBrowserPages(form *settingsState) {
	form.Pages = nil
	if a.desktop == nil {
		form.PageStatus = "当前构建没有桌面模块，无法读取网页"
		return
	}
	pages, err := a.desktop.BrowserPages()
	if err != nil {
		form.PageStatus = "读取失败：" + err.Error()
		return
	}
	for _, page := range pages {
		label := page.App
		if page.Title != "" {
			label += " · " + page.Title
		}
		form.Pages = append(form.Pages, pageChoice{Label: label, URL: page.URL})
	}
	if len(form.Pages) == 0 {
		form.PageStatus = noPagesHint
		return
	}
	form.PageStatus = ""
}

// cleanList trims a list's entries and drops the empty ones and repeats.
func cleanList(list []string) []string {
	var out []string
	for _, s := range list {
		if s = strings.TrimSpace(s); s != "" && !hasItem(out, s) {
			out = append(out, s)
		}
	}
	return out
}

func hasItem(list []string, s string) bool {
	for _, have := range list {
		if have == s {
			return true
		}
	}
	return false
}

// insertUnique puts s back at i, as an undo does, unless it is there.
func insertUnique(list []string, i int, s string) []string {
	if hasItem(list, s) {
		return list
	}
	if i < 0 || i > len(list) {
		i = len(list)
	}
	out := append([]string(nil), list[:i]...)
	out = append(out, s)
	return append(out, list[i:]...)
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func max(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
