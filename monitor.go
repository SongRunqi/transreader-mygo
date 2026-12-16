package main

import (
	"log"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"transreader-go/modules/desktop"
)

// monitor watches the text a user selects in other apps, and hands it to the
// app: the selection bar shows beside it, or — when the settings say to
// translate at once — a single word is looked up, a sentence translated.
//
// It polls rather than listening for events, as the Python version did: the
// accessibility API has no notification for "the selection changed" that is
// both immediate and reliable across apps.
type monitor struct {
	app           *app
	desktop       desktop.System
	running       bool
	stop          chan struct{}
	mu            sync.Mutex
	lastApp       string
	lastURL       string
	fired         string // the text handed over last; an unchanged selection stays put
	firedAt       time.Time
	wasDown       bool
	downAt        time.Time
	lastUp        time.Time
	gestureAt     time.Time
	lastClipboard string
	lastSeenApp   string
	lastSeenText  string
	lastSeenAt    string
	lastDecision  string
	lastLogged    string
	// upAt is where the pointer let the last selection gesture go, which is
	// where the selection bar shows.
	upAt      mygo.Point
	upKnown   bool
	downOnBar bool // the button went down over the selection bar
	// downPt is where the pointer pressed, to tell a drag from a click.
	downPt    mygo.Point
	downKnown bool
	// pointer reads where the pointer is; nil reads the screen.
	pointer func() (mygo.Point, bool)
}

// dragSlop is how far, in points, the pointer has to move between press and
// release for the press to count as a drag that selects text.
const dragSlop = 4

// pointerAt reads where the pointer is, when that can be known.
func (m *monitor) pointerAt() (mygo.Point, bool) {
	if m.pointer != nil {
		return m.pointer()
	}
	if m.app != nil {
		return m.app.cursorPoint()
	}
	return mygo.Point{}, false
}

var wordRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z'-]{0,38}$`)

func newMonitor(a *app, sys desktop.System) *monitor {
	return &monitor{app: a, desktop: sys}
}

// noteOwnCopy tells the monitor that the app itself put text on the
// clipboard, so clipboard mode does not translate it as the reader's copy.
func (m *monitor) noteOwnCopy(text string) {
	m.mu.Lock()
	m.lastClipboard = text
	m.mu.Unlock()
}

func (m *monitor) isRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

func (m *monitor) start() {
	m.mu.Lock()
	if m.running {
		m.mu.Unlock()
		return
	}
	m.running = true
	m.stop = make(chan struct{})
	stop := m.stop
	m.mu.Unlock()
	go m.loop(stop)
}

func (m *monitor) halt() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	m.running = false
	close(m.stop)
	m.mu.Unlock()
}

// loop polls the selection and the mouse at the configured interval.
func (m *monitor) loop(stop chan struct{}) {
	interval := time.Duration(m.app.cfg.MonitorInterval) * time.Millisecond
	if interval <= 0 {
		interval = 500 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	gestureTicker := time.NewTicker(20 * time.Millisecond)
	defer gestureTicker.Stop()

	go func() {
		for {
			select {
			case <-stop:
				return
			case <-gestureTicker.C:
				m.watchMouse()
			}
		}
	}()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			m.poll()
		}
	}
}

// watchMouse records a selection gesture: a drag held long enough, or a
// second click quickly after the first, which selects a word or a paragraph.
func (m *monitor) watchMouse() {
	down := m.desktop.MouseDown()
	now := time.Now()
	if m.app != nil {
		m.app.trackBarPointer(down)
	}
	m.mu.Lock()
	wasDown := m.wasDown
	m.wasDown = down
	m.mu.Unlock()

	switch {
	case down && !wasDown:
		onBar := false
		if m.app != nil {
			onBar = m.app.barPressed()
		}
		pt, known := m.pointerAt()
		m.mu.Lock()
		m.downAt = now
		m.downOnBar = onBar
		m.downPt, m.downKnown = pt, known
		m.mu.Unlock()
	case !down && wasDown:
		m.mu.Lock()
		held := now.Sub(m.downAt)
		rapid := !m.lastUp.IsZero() && now.Sub(m.lastUp) < 500*time.Millisecond
		m.lastUp = now
		onBar := m.downOnBar
		downPt, downKnown := m.downPt, m.downKnown
		m.mu.Unlock()
		at, known := m.pointerAt()
		// A quick flick across a few words selects them as well as a slow
		// drag does: what tells it from a plain click is that it moved.
		moved := downKnown && known &&
			(absInt(at.X-downPt.X) > dragSlop || absInt(at.Y-downPt.Y) > dragSlop)
		// A click on the bar is the reader answering it, not a new
		// selection, however soon it follows the one that brought it up.
		if !onBar && (held >= 300*time.Millisecond || rapid || moved) {
			m.mu.Lock()
			m.gestureAt = now
			m.upAt, m.upKnown = at, known
			m.mu.Unlock()
		}
	}
}

// lastSeen reports what the monitor looked at last, for /api/status.
func (m *monitor) lastSeen() (app, text, at, decision string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.lastSeenApp, m.lastSeenText, m.lastSeenAt, m.lastDecision
}

// note records what the monitor looked at and what it decided.
func (m *monitor) note(app, text, decision string) {
	m.mu.Lock()
	m.lastSeenApp, m.lastSeenText, m.lastDecision = app, text, decision
	m.lastSeenAt = time.Now().Format("15:04:05.000")
	m.mu.Unlock()
	if decision != "已触发" && decision != m.lastLogged {
		log.Printf("monitor: %s %q -> %s", app, truncate(text, 40), decision)
		m.lastLogged = decision
	}
}

// poll reads the selection once, and hands it over when it is new and worth
// translating.
func (m *monitor) poll() {
	cfg := m.app.cfg

	app, err := m.desktop.FocusedApp()
	if err != nil {
		return
	}
	if m.app != nil {
		m.app.tickFloatBar(app.PID)
	}
	barMode := cfg.selectionBarEnabled()
	if !m.monitored(app) {
		reason := "前台应用不在监控列表"
		if cfg.appsExcluded() {
			reason = "前台应用在排除列表"
		}
		m.note(app.Name, "", reason)
		m.mu.Lock()
		if app.Name != m.lastApp {
			m.lastApp = app.Name
		}
		m.mu.Unlock()
		return
	}
	if m.desktop.MouseDown() {
		m.note(app.Name, "", "正在拖动选择")
		return // still selecting
	}

	m.mu.Lock()
	switched := app.Name != m.lastApp
	m.lastApp = app.Name
	if switched {
		m.fired = ""
	}
	fired := m.fired
	m.mu.Unlock()
	if switched {
		return // never fire on text that was selected before the switch
	}

	// Copying is only safe just after the user selected something: a Cmd+C
	// sent at any other time would replace what they have on the clipboard.
	m.mu.Lock()
	fresh := time.Since(m.gestureAt) < 800*time.Millisecond
	gestureAt, firedAt := m.gestureAt, m.firedAt
	upAt, upKnown := m.upAt, m.upKnown
	downPt, downKnown := m.downPt, m.downKnown
	m.mu.Unlock()

	// Clipboard mode: translate what the user copies, in any app.
	if m.app.cfg.ClipboardTranslateEnabled {
		clip := mygo.Clipboard.ReadText()
		m.mu.Lock()
		copied := strings.TrimSpace(clip) != "" && clip != m.lastClipboard
		if copied {
			m.lastClipboard = clip
		}
		m.mu.Unlock()
		if copied {
			m.app.enqueue(strings.TrimSpace(clip), "paste")
			return
		}
	}

	// The bar answers a selection the reader just made with the pointer. Text
	// that was selected all along — seen again after switching back to the
	// app, say — brings nothing up.
	if barMode && time.Since(gestureAt) > barGestureWindow {
		m.note(app.Name, "", "等待新的选中手势")
		return
	}

	target, err := m.desktop.FocusedTarget(app.PID)
	var text string
	if err == nil {
		text = m.readSelection(app, target, fresh)
	} else if fresh {
		if copied, copyErr := m.desktop.CopySelection(app.PID); copyErr == nil {
			text = copied
		}
	}
	text = strings.TrimSpace(text)
	if text == "" {
		m.note(app.Name, "", "没有读到选中文字")
		return
	}
	if len(text) < 2 {
		m.note(app.Name, text, "太短")
		return
	}
	if barMode {
		// The same text selected again by a new gesture is a new ask.
		if text == fired && !gestureAt.After(firedAt) {
			m.note(app.Name, text, "同一段文字，已处理过")
			return
		}
	} else if text == fired || m.latestIs(text) {
		m.note(app.Name, text, "同一段文字，已处理过")
		return
	}

	// A bare URL is not something to translate.
	lower := strings.ToLower(text)
	for _, prefix := range []string{"http://", "https://", "ftp://", "www."} {
		if strings.HasPrefix(lower, prefix) {
			m.note(app.Name, text, "是网址，不翻译")
			return
		}
	}
	// Only English: more than half of the characters are ASCII letters.
	letters := 0
	for _, r := range text {
		if r < 128 && ((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')) {
			letters++
		}
	}
	if float64(letters)/float64(len(text)) <= 0.5 {
		m.note(app.Name, text, "不是英文")
		return
	}
	url := m.currentURL(app)
	if url != "" {
		for _, pattern := range cfg.ExcludedURLs {
			if pattern != "" && strings.Contains(url, pattern) {
				m.note(app.Name, text, "网址在排除列表")
				return
			}
		}
		m.mu.Lock()
		m.lastURL = url
		m.mu.Unlock()
	}

	m.mu.Lock()
	m.fired = text
	m.firedAt = time.Now()
	m.mu.Unlock()

	if barMode {
		m.note(app.Name, text, "已显示操作条")
		m.app.offerSelection(barSelection{
			Text: text, App: app.Name, PID: app.PID, URL: url,
			At: upAt, HasPoint: upKnown,
			From: downPt, HasFrom: downKnown && upKnown,
		})
		return
	}

	m.note(app.Name, text, "已触发")
	if wordRe.MatchString(text) {
		log.Printf("monitor: word %q from %s", text, app.Name)
		m.app.lookUpWord(text, app.Name, m.lastURL)
		return
	}
	if cfg.LongTextThreshold > 0 && len(text) > cfg.LongTextThreshold {
		log.Printf("monitor: %d chars from %s, asking", len(text), app.Name)
		m.app.askLongText(text, app.Name, url)
		return
	}
	log.Printf("monitor: %d chars from %s", len(text), app.Name)
	it := m.app.enqueue(text, "selection")
	m.app.noteSource(it, app.Name, url)
	m.app.watchForCopy(it, text)
}

// latestIs reports whether the newest result in the window is this same text.
// A poll can see an unchanged selection after an app switch reset what the
// monitor fired, or after the translation came from somewhere else; either way
// there is nothing new to translate.
func (m *monitor) latestIs(text string) bool {
	if m.app == nil {
		return false
	}
	m.app.mu.Lock()
	defer m.app.mu.Unlock()
	if len(m.app.items) == 0 {
		return false
	}
	return normalizeSpace(m.app.items[0].Text) == normalizeSpace(text)
}

// readSelection reads the focused element's selection, falling back to the
// app's own and then to a copy, as the Python version did.
func (m *monitor) readSelection(app desktop.App, target desktop.Target, allowCopy bool) string {
	text, err := target.Text()
	// A toolbar holds the app's own chrome, as a browser's address bar does:
	// never translate its text, and never copy it either.
	if err == nil && text.InToolbar {
		return ""
	}
	// Only a selection counts. An element with nothing selected reports its
	// whole value instead, which while the user types is just the text in the
	// box: translating that would fire on every keystroke.
	if err == nil && !text.WholeValue && strings.TrimSpace(text.Value) != "" {
		return text.Value
	}
	if !allowCopy {
		return ""
	}
	// Web views and Electron apps answer at app level only: copy instead.
	if copied, err := m.desktop.CopySelection(app.PID); err == nil {
		return copied
	}
	return ""
}

// currentURL reads the document URL of the frontmost window, which browsers
// expose through the accessibility API.
func (m *monitor) currentURL(app desktop.App) string {
	return m.desktop.DocumentURL(app.PID)
}

// monitored reports whether an app is monitored: an include list is a
// whitelist, an exclude list a blacklist, and an empty list leaves every app
// as it is.
func (m *monitor) monitored(app desktop.App) bool {
	cfg := m.app.cfg
	if cfg.appsExcluded() {
		return !matchesApp(app, cfg.ExcludedApps)
	}
	if len(cfg.IncludedApps) == 0 {
		return true
	}
	return matchesApp(app, cfg.IncludedApps)
}

// matchesApp reports whether an app is one the list names, by name or bundle
// identifier. A name of six characters or more may be part of the app's, so
// "Chrome" finds "Google Chrome".
func matchesApp(app desktop.App, list []string) bool {
	if app.Name == "" {
		return false
	}
	name := strings.ToLower(app.Name)
	bundle := strings.ToLower(app.BundleID)
	for _, want := range list {
		want = strings.ToLower(strings.TrimSpace(want))
		if want == "" {
			continue
		}
		if want == name || (bundle != "" && want == bundle) {
			return true
		}
		if len(want) >= 6 && (strings.Contains(name, want) || (bundle != "" && strings.Contains(bundle, want))) {
			return true
		}
	}
	return false
}

// applyMonitorState starts or stops monitoring as the config now says.
func (a *app) applyMonitorState() {
	if a.monitor == nil {
		return
	}
	if a.cfg.MonitorEnabled {
		a.monitor.start()
	} else {
		a.monitor.halt()
	}
}

// toggleMonitor flips monitoring, as the menu item does.
func (a *app) toggleMonitor() {
	a.cfg.MonitorEnabled = !a.cfg.MonitorEnabled
	_ = a.cfg.save()
	a.applyMonitorState()
	if a.cfg.MonitorEnabled {
		a.setStatus("划词监控已开启")
	} else {
		a.setStatus("划词监控已关闭")
	}
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
