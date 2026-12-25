package main

import (
	"log"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo"

	"transreader-go/modules/desktop"
)

// monitor watches the text a user selects in other apps, and hands it to the
// app: the selection bar shows beside it, or — when the settings say so — the
// result card answers it at once.
//
// It reads the selection once, when the mouse lets go of a selection gesture
// (a drag, a held press, a double click), rather than polling: the
// accessibility API has no notification for "the selection changed" that is
// both immediate and reliable across apps, and a gesture is what tells a
// selection the reader just made from one that was there all along.
//
// The same pointer watch also looks after the bar and the result card while
// either shows, whether or not monitoring is on: a press away from them, or
// another app coming to the front, takes them away.
type monitor struct {
	app      *app
	desktop  desktop.System
	running  bool
	watching bool // the pointer watch has started; it runs for the app's life
	mu       sync.Mutex
	// reading lets one selection be read at a time: each gesture's read
	// runs on its own goroutine, and two reads at once would press Cmd+C
	// over each other.
	reading sync.Mutex
	wasDown bool
	downAt  time.Time
	lastUp  time.Time
	// seq counts selection gestures: a read waits a moment for the
	// selection to settle, and only the newest gesture's read goes on.
	seq          uint64
	lastFront    time.Time
	lastSeenApp  string
	lastSeenText string
	lastSeenAt   string
	lastDecision string
	lastLogged   string
	downOnBar    bool // the button went down over the selection bar or the card
	// downInShot is a press while the system's screenshot tool showed: the
	// drag that follows draws a region, and the screenshot is on its way to
	// the clipboard, which a Cmd+C must not race.
	downInShot bool
	// downPt is where the pointer pressed, to tell a drag from a click.
	downPt    mygo.Point
	downKnown bool
	// pointer reads where the pointer is; nil reads the screen.
	pointer func() (mygo.Point, bool)
	// selfPID is this app's process, whose own windows are never read;
	// zero means os.Getpid().
	selfPID int
}

// selectionGesture is a mouse release that may have made a selection: where
// the pointer let go and where it pressed, which is where the bar shows.
type selectionGesture struct {
	seq       uint64
	at        mygo.Point
	known     bool
	from      mygo.Point
	fromKnown bool
}

const (
	// dragSlop is how far, in points, the pointer has to move between press
	// and release for the press to count as a drag that selects text.
	dragSlop = 4
	// pointerEvery is how often the pointer watch looks at the mouse.
	pointerEvery = 20 * time.Millisecond
	// frontEvery is how often, while the bar or the card shows, the watch
	// asks which app is in front.
	frontEvery = 400 * time.Millisecond
	// selectionSettle is how long after the release the selection is read:
	// some apps update it a moment after the mouse goes up.
	selectionSettle = 80 * time.Millisecond
)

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

// self is this app's process id.
func (m *monitor) self() int {
	if m.selfPID != 0 {
		return m.selfPID
	}
	return os.Getpid()
}

var wordRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z'-]{0,38}$`)

func newMonitor(a *app, sys desktop.System) *monitor {
	return &monitor{app: a, desktop: sys}
}

func (m *monitor) isRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running
}

// start turns monitoring on.
func (m *monitor) start() {
	m.mu.Lock()
	m.running = true
	m.mu.Unlock()
	m.watch()
}

// halt turns monitoring off. The pointer watch goes on, for the bar and the
// card.
func (m *monitor) halt() {
	m.mu.Lock()
	m.running = false
	m.mu.Unlock()
}

// watch starts the pointer watch, once.
func (m *monitor) watch() {
	m.mu.Lock()
	if m.watching {
		m.mu.Unlock()
		return
	}
	m.watching = true
	m.mu.Unlock()
	go func() {
		ticker := time.NewTicker(pointerEvery)
		defer ticker.Stop()
		for now := range ticker.C {
			m.tick(now)
		}
	}()
}

// tick is one look at the mouse. With monitoring off and nothing showing,
// it does not even read the button.
func (m *monitor) tick(now time.Time) {
	running := m.isRunning()
	overlay := m.app != nil && m.app.overlayShown()
	if !running && !overlay {
		m.mu.Lock()
		m.wasDown = false
		m.mu.Unlock()
		return
	}
	down := m.desktop.MouseDown()
	if overlay {
		m.app.trackBarPointer(down)
		m.mu.Lock()
		due := now.Sub(m.lastFront) >= frontEvery
		if due {
			m.lastFront = now
		}
		m.mu.Unlock()
		if due {
			if front, err := m.desktop.FocusedApp(); err == nil {
				m.app.tickFloatBar(front.PID)
			}
		}
	}
	if g, ok := m.watchMouse(down, now, running); ok {
		go func() {
			time.Sleep(selectionSettle)
			m.reading.Lock()
			defer m.reading.Unlock()
			// A newer gesture may have come while an older read held the
			// lock: only the newest is read.
			if m.latest(g.seq) {
				m.handle(g)
			}
		}()
	}
}

// latest reports whether a gesture is still the newest one.
func (m *monitor) latest(seq uint64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.seq == seq
}

// watchMouse follows the button. A press away from the bar or the card takes
// them away; a release that ends a selection gesture — a drag, a press held
// long enough, or a second click quickly after the first, which selects a
// word or a paragraph — is returned for reading when monitoring is on.
func (m *monitor) watchMouse(down bool, now time.Time, running bool) (selectionGesture, bool) {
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
		shot := running && m.desktop.ScreenshotActive()
		m.mu.Lock()
		m.downAt = now
		m.downOnBar = onBar
		m.downInShot = shot
		m.downPt, m.downKnown = pt, known
		m.mu.Unlock()
	case !down && wasDown:
		m.mu.Lock()
		held := now.Sub(m.downAt)
		rapid := !m.lastUp.IsZero() && now.Sub(m.lastUp) < 500*time.Millisecond
		m.lastUp = now
		onBar := m.downOnBar
		shot := m.downInShot
		downPt, downKnown := m.downPt, m.downKnown
		m.mu.Unlock()
		if !running {
			return selectionGesture{}, false
		}
		if shot {
			m.note("", "", "截图中，不读取")
			return selectionGesture{}, false
		}
		at, known := m.pointerAt()
		// A quick flick across a few words selects them as well as a slow
		// drag does: what tells it from a plain click is that it moved.
		moved := downKnown && known &&
			(absInt(at.X-downPt.X) > dragSlop || absInt(at.Y-downPt.Y) > dragSlop)
		// A click on the bar or the card is the reader answering it, not a
		// new selection, however soon it follows the one that brought it up.
		if onBar || !(held >= 300*time.Millisecond || rapid || moved) {
			return selectionGesture{}, false
		}
		m.mu.Lock()
		m.seq++
		g := selectionGesture{
			seq: m.seq, at: at, known: known,
			from: downPt, fromKnown: downKnown && known,
		}
		m.mu.Unlock()
		return g, true
	}
	return selectionGesture{}, false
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
	logIt := decision != m.lastLogged
	m.lastLogged = decision
	m.mu.Unlock()
	if logIt {
		log.Printf("monitor: %s %q -> %s", app, truncate(text, 40), decision)
	}
}

// handle reads the selection a gesture made, and hands it over when it is
// worth translating. Every gesture is a new ask, the same text selected
// again included.
func (m *monitor) handle(g selectionGesture) {
	if !m.isRunning() {
		return
	}
	cfg := m.app.cfg
	app, err := m.desktop.FocusedApp()
	if err != nil {
		return
	}
	// The app's own windows have their own selection: the main window and
	// the card pick words in place.
	if app.PID == m.self() {
		m.note(app.Name, "", "是本应用的窗口")
		return
	}
	if !m.monitored(app) {
		reason := "前台应用不在监控列表"
		if cfg.AppsExcluded() {
			reason = "前台应用在排除列表"
		}
		m.note(app.Name, "", reason)
		return
	}

	var text string
	if target, err := m.desktop.FocusedTarget(app.PID); err == nil {
		text = m.readSelection(app, target)
	} else {
		text = m.copySelection(app.PID)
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
	for _, pattern := range cfg.ExcludedURLs {
		if url != "" && pattern != "" && strings.Contains(url, pattern) {
			m.note(app.Name, text, "网址在排除列表")
			return
		}
	}

	sel := barSelection{
		Text: text, App: app.Name, PID: app.PID, URL: url,
		At: g.at, HasPoint: g.known,
		From: g.from, HasFrom: g.fromKnown,
	}
	if m.app.selectionMade(sel) {
		m.note(app.Name, text, "已出结果卡")
	} else {
		m.note(app.Name, text, "已显示操作条")
	}
}

// readSelection reads the focused element's selection, falling back to a
// copy, as the Python version did.
func (m *monitor) readSelection(app desktop.App, target desktop.Target) string {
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
		// Browsers can report a selection over a heading and the paragraph
		// under it as one run with nothing between them ("The basicsGet
		// done…"). Where the text looks glued, the copy keeps the line
		// break; it is used only when it is the same text otherwise.
		if looksGlued(text.Value) && !nativeTextRole(text.Role) {
			if copied := m.copySelection(app.PID); sameLetters(copied, text.Value) {
				return copied
			}
		}
		return text.Value
	}
	// Web views and Electron apps answer at app level only: copy instead.
	return m.copySelection(app.PID)
}

// gluedRe finds a lower-case word running into a capitalised one, or a full
// stop running into the next sentence: what two blocks of a page look like
// when their text is joined with nothing between them.
var gluedRe = regexp.MustCompile(`\p{Ll}\p{Lu}\p{Ll}|[.!?:]\p{Lu}\p{Ll}`)

// looksGlued reports whether a selection of more than one word may be two
// blocks run together. A single word such as JavaScript is left alone.
func looksGlued(s string) bool {
	return strings.ContainsAny(strings.TrimSpace(s), " \t\n") && gluedRe.MatchString(s)
}

// nativeTextRole reports whether the role is a native text control, whose
// selected text keeps its own line breaks.
func nativeTextRole(role string) bool {
	switch role {
	case "AXTextField", "AXTextArea", "AXComboBox", "AXSearchField":
		return true
	}
	return false
}

// sameLetters reports whether a and b are the same text apart from spacing
// and line breaks.
func sameLetters(a, b string) bool {
	strip := func(s string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsSpace(r) {
				return -1
			}
			return r
		}, s)
	}
	return strings.TrimSpace(a) != "" && strip(a) == strip(b)
}

// copySelection copies the app's selection with Cmd+C and puts back what the
// clipboard held before, so reading a selection never costs the reader what
// they had copied. A copy that copied nothing puts nothing back: writing the
// old contents again would be one more entry in a clipboard history app, and
// could bury a screenshot that landed meanwhile.
func (m *monitor) copySelection(pid int) string {
	clipboardMu.Lock()
	defer clipboardMu.Unlock()
	restore := func() {}
	if m.app != nil {
		restore = m.app.keepClipboard()
	}
	copied, err := m.desktop.CopySelection(pid)
	if err != nil {
		return ""
	}
	restore()
	return copied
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
	if cfg.AppsExcluded() {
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
	_ = a.cfg.Save()
	a.applyMonitorState()
	if a.cfg.MonitorEnabled {
		a.announce("划词监控已开启")
	} else {
		a.announce("划词监控已关闭")
	}
}

func absInt(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
