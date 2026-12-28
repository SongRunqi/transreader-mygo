package main

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"transreader-go/internal/config"
	"transreader-go/modules/desktop"
)

// The tabs of the icon rail.
const (
	tabResults  = 0
	tabVocab    = 1
	tabReading  = 2
	tabStats    = 3
	tabSettings = 4
)

// The kinds of item the results list shows.
const (
	kindTranslation = "translation"
	kindWord        = "word"
)

// item is one entry of the results list: a translation or a word lookup.
type item struct {
	ID        int64
	Kind      string
	Text      string
	Source    string
	SourceApp string
	SourceURL string
	Started   time.Time
	Sentences []Sentence
	cards     []*cardPart // one per sentence, the last one may still stream
	historyID int64       // the row the translation was saved in
	Word      *wordResult
	Status    string // "loading", "done" or "error"
	Err       string
	Silent    bool // the user copied instead of translating: show nothing
	Elapsed   time.Duration
	// inCard is set when the result card beside the selection shows the item:
	// the main window then stays where it is until the reader asks for it.
	inCard bool
	// retrying is set while the request runs again after its connection
	// dropped before any answer came.
	retrying bool
	// analyzing is set while the model works on the grammar of sentences
	// DeepL already translated.
	analyzing bool
	// Note is said under a translation that worked but is missing part, as
	// when DeepL translated and the grammar analysis failed.
	Note string
}

// app is the state the window shows.
type app struct {
	cfg      *config.Config
	client   *chatClient
	desktop  desktop.System
	store    *history
	vocab    *vocab
	monitor  *monitor
	guide    *permissionGuide
	explain  *explainState
	wordDrag wordDrag
	wordPop  *wordPopState
	// drawingCard is set while the result card's view builds: a pick, a
	// looked-up word or a question made there belongs to the card, which
	// draws it in its own flow, and the main window leaves it alone, though
	// it may list the same sentence.
	drawingCard bool
	audio       audioPlayer
	demoStop    chan struct{}
	scroll      ui.ScrollState
	quitting    bool // the app is on its way out: let the windows close
	scrollTop   bool // a new block arrived: show it at the top

	// what the tree is drawing, for the pieces that explain themselves
	drawItem     *item
	drawSentence *Sentence
	drawIndex    int
	lastSel      int // for tests: how many parts a selection held
	win          *mygo.Window

	mu           sync.Mutex
	items        []*item // newest first
	compose      composerState
	tab          int
	pinned       bool
	themeMode    int // 0 follows the system, 1 light, 2 dark
	collapsed    map[string]bool
	status       string
	installOpen  bool
	installBusy  bool
	installMsg   string
	cancels      map[int64]context.CancelFunc
	words        []vocabEntry
	reading      readingState
	vocabUI      vocabUIState // the 词库 tab's choice, lookups and undo
	stats        statsState
	search       string
	settingsForm settingsState

	// settings page: the shortcut being recorded, and whether the recorder
	// still needs the keyboard focus.
	recording     string
	focusRecorder bool
	// recordMods are the modifiers held while recording, shown as they are
	// pressed; settingsTest is the last connection test's outcome.
	recordMods   ui.Modifiers
	settingsTest connTest
	// engineTests are the outcomes of the settings page's engine tests, by
	// engine.
	engineTests map[string]connTest
	// ttsError is why Bing's voice last failed, empty once it reads again.
	ttsError string

	// root is the window's whole view, whose committed box tells how much room
	// there is for a panel that must fit in it.
	root ui.Handle
	// composerInput is the translation tab's input, which the 查询 shortcut
	// puts the cursor in.
	composerInput ui.Handle

	// examplesOpen holds the words whose example sentences the reader opened;
	// they stay folded until asked for.
	examplesOpen map[string]bool

	// selection is the part of a sentence picked by hand, which the bar beside
	// it acts on; dismissedSel is text selected in a card whose bar was closed.
	selection    *phraseSelection
	dismissedSel dismissedText

	// bar is a selection made in another app, shown in the panel barWin
	// beside it since barShownAt.
	bar        *barSelection
	barShownAt time.Time
	barWin     *mygo.Window
	// barHover and barPress are the button of the bar under the pointer and
	// the one it presses, -1 for none; barCopied shows 已复制.
	barHover, barPress int
	barCopied          bool

	// card is the result of the bar's 查词 or 翻译, shown in the panel cardWin
	// beside the selection instead of in the main window (see resultcard.go).
	card    *resultCard
	cardWin atomic.Pointer[mygo.Window]

	// clipKeeper saves the clipboard and returns what puts it back; nil, as
	// in tests, leaves the clipboard alone.
	clipKeeper func() func()
	// cardH is the card's height as its view last measured it, 0 before.
	cardH int
	// cardRoom is the most height the card can take on its side of the
	// selection, which its panel is sized for; cardUp has the card over the
	// selection, drawn at the bottom of its panel. cardRect is where the
	// card shows on the screen, which takes the pointer; the rest of the
	// panel lets it through. All set as the card is placed.
	cardRoom int
	cardUp   bool
	cardRect mygo.Rectangle
	// cardReveal counts the card's frames still to draw, unseen, before its
	// panel shows: a panel shown again would show the last card's frame for
	// a moment, and the new card only after it.
	cardReveal int
	// cardRevealGen counts the times the card's panel was placed unseen, so
	// that the wait for one shows no later one early.
	cardRevealGen int
	// cardFrameRoom is cardRoom as the card's frame draws it; cardBodyH the
	// height its body took in the last frame, and cardChrome the rest of the
	// card's height, which cardBodyLimit leaves room for. Main thread only.
	cardFrameRoom int
	cardBodyH     float32
	cardChrome    int
	// mainDrawnAt is when a translation streaming into the card last redrew
	// the main window, in UnixNano (see refreshStreaming).
	mainDrawnAt atomic.Int64
	// cardScroll is where the card's body is scrolled to.
	cardScroll ui.ScrollState
	// treeFoldTop starts the tree's top-level parts folded, as the card
	// draws it: the sentence above it already shows every word.
	treeFoldTop bool
}

func newApp(cfg *config.Config) *app {
	return &app{
		cfg:       cfg,
		collapsed: map[string]bool{},
		cancels:   map[int64]context.CancelFunc{},
		compose:   composerState{at: -1},
	}
}

// showWindow shows the window without taking the focus from the app the user
// is reading in.
func (a *app) showWindow() {
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.ShowInactive()
}

func (a *app) focusWindow() {
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	a.win.Focus()
}

// openInput brings the window up on the translation tab with the cursor in
// its input, from wherever the reader was: another app, another tab, the
// window hidden, closed or minimized. What was being typed stays, so a
// second press only puts the cursor back.
func (a *app) openInput() {
	if a.tab != tabResults {
		a.selectTab(tabResults)
	}
	a.focusWindow()
	// The input may not be built yet, on another tab or in a window that was
	// hidden: the handle waits for it and focuses it on the next frame.
	a.composerInput.Focus()
	a.refresh()
}

func (a *app) toggleWindow() {
	if a.win == nil || a.win.IsDestroyed() {
		return
	}
	if a.win.IsVisible() && a.win.IsFocused() {
		a.win.Hide()
		return
	}
	a.focusWindow()
}

// enqueue adds a translation task and starts it. The window shows at once for
// every trigger but a text selection, which shows it once there is something
// to read: a selection is often just a copy, and a window flashing there would
// be in the way.
func (a *app) enqueue(text, source string) *item {
	return a.startTranslation(text, source, false)
}

// enqueueInCard translates a selection for the result card: the item joins
// the results as any translation does, but the window does not come up for it.
func (a *app) enqueueInCard(text, source string) *item {
	return a.startTranslation(text, source, true)
}

func (a *app) startTranslation(text, source string, inCard bool) *item {
	it := &item{
		ID:      time.Now().UnixNano(),
		Kind:    kindTranslation,
		Text:    text,
		Source:  source,
		Started: time.Now(),
		Status:  "loading",
		inCard:  inCard,
	}
	a.prepend(it)
	if !inCard {
		a.showWindow()
	}
	a.refresh()
	go a.run(it)
	return it
}

// prepend puts an item at the top of the results.
func (a *app) prepend(it *item) {
	a.mu.Lock()
	a.items = append([]*item{it}, a.items...)
	a.status = ""
	a.scrollTop = true
	a.wordPop = nil // the page closed a word popup when a block arrived
	a.mu.Unlock()
}

// run translates one item, updating it as sentences stream in.
func (a *app) run(it *item) {
	ctx, cancel := context.WithTimeout(context.Background(), a.cfg.Timeout())
	a.mu.Lock()
	a.cancels[it.ID] = cancel
	a.mu.Unlock()
	defer func() {
		cancel()
		a.mu.Lock()
		delete(a.cancels, it.ID)
		a.mu.Unlock()
	}()

	shown := it.Source != "selection" || it.inCard
	ctx = withRetryNotice(ctx, func() {
		a.mu.Lock()
		it.retrying = true
		a.mu.Unlock()
		a.refresh()
	})
	handle := func(u StreamUpdate) {
		a.mu.Lock()
		it.retrying = false
		if u.Revise && u.Idx < len(it.cards) {
			// The model adding its grammar to a sentence DeepL translated.
			it.analyzing = true
			part := it.cards[u.Idx]
			if u.Final != nil {
				part.s = *u.Final
				if u.Idx < len(it.Sentences) {
					it.Sentences[u.Idx] = *u.Final
				}
			} else {
				applyUpdate(&part.s, u)
			}
			a.mu.Unlock()
			if it.inCard {
				a.refreshStreaming()
			} else {
				a.refresh()
			}
			return
		}
		if u.Final != nil {
			part := currentPart(it)
			part.s = *u.Final
			part.done = true
			it.Sentences = append(it.Sentences, *u.Final)
		} else {
			part := currentPart(it)
			if part.done {
				part = &cardPart{}
				it.cards = append(it.cards, part)
			}
			applyUpdate(&part.s, u)
		}
		a.mu.Unlock()
		if !shown {
			shown = true
			a.showWindow()
		}
		if it.inCard {
			a.refreshStreaming()
		} else {
			a.refresh()
		}
	}

	var err error
	if it.Source == "demo" {
		// The demo replays a recorded reply through the same parser, so what
		// shows is exactly what a translation shows.
		a.demoStream(it.Text, handle)
	} else {
		err = translate(ctx, a.cfg, a.client, it.Text, handle)
		if a.cfg.UseDeepL() {
			go a.refreshDeepLUsage(20 * time.Second)
		}
	}

	a.mu.Lock()
	it.retrying = false
	it.analyzing = false
	it.Elapsed = time.Since(it.Started)
	var analysisErr *analysisError
	if errors.As(err, &analysisErr) && len(it.Sentences) > 0 {
		// DeepL's translation stands; only its grammar is missing.
		it.Note = analysisErr.Error()
		err = nil
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		it.Status, it.Err = "error", "请求超时"
	case errors.Is(err, context.Canceled):
		it.Status, it.Err = "error", "已取消"
	case err != nil:
		it.Status, it.Err = "error", err.Error()
	case len(it.Sentences) == 0:
		it.Status, it.Err = "error", "翻译结果为空"
	default:
		it.Status = "done"
	}
	status := it.Status
	sentences := append([]Sentence(nil), it.Sentences...)
	elapsed := it.Elapsed
	appName, url := it.SourceApp, it.SourceURL
	silent := it.Silent
	a.status = ""
	a.mu.Unlock()

	// A selection only showed the window once its first sentence arrived. If
	// none did, as when the provider failed, show it now: the error belongs in
	// the window, not in a hidden one. A copied selection stays silent.
	if !shown && !silent {
		a.showWindow()
	}

	switch status {
	case "done":
		a.notify("done", "翻译完成", sentences[0].ZH)
	case "error":
		if it.Err != "" && !it.Silent {
			a.notify("error", "翻译失败", it.Err)
		}
	}
	if status == "done" && a.store != nil && len(sentences) > 0 && it.Source != "demo" {
		if id, err := a.store.saveTranslation(it.Started, sentences, appName, url, elapsed); err == nil {
			a.mu.Lock()
			it.historyID = id
			a.mu.Unlock()
		}
	}
	a.refresh()
}

// lookUpWord looks a word up and shows it at the top of the results.
func (a *app) lookUpWord(word, appName, url string) *item {
	return a.startLookup(word, appName, url, "selection", false)
}

// lookUpWordInCard looks a word up for the result card, leaving the window
// where it is.
func (a *app) lookUpWordInCard(word, appName, url string) *item {
	return a.startLookup(word, appName, url, "selection", true)
}

func (a *app) startLookup(word, appName, url, source string, inCard bool) *item {
	it := &item{
		ID:        time.Now().UnixNano(),
		Kind:      kindWord,
		Text:      word,
		Source:    source,
		SourceApp: appName,
		SourceURL: url,
		Started:   time.Now(),
		Status:    "loading",
		inCard:    inCard,
	}
	a.prepend(it)
	a.refresh()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), a.cfg.Timeout())
		defer cancel()
		result := lookupWord(ctx, a.cfg, a.client, word)
		a.mu.Lock()
		it.Word = &result
		it.Elapsed = time.Since(it.Started)
		if result.Error != "" {
			it.Status, it.Err = "error", result.Error
		} else {
			it.Status = "done"
		}
		a.mu.Unlock()
		// The lookup has no streaming text to show while it runs, so the
		// window comes up once its card is ready to read — unless the result
		// card beside the selection shows it.
		if !inCard {
			a.showWindow()
		}
		if result.Error == "" && a.store != nil {
			_ = a.store.saveWordLookup(it.Started, result, appName, url)
		}
		a.refresh()
	}()
	return it
}

// noteSource records where an item came from, for the reading history.
func (a *app) noteSource(it *item, appName, url string) {
	a.mu.Lock()
	it.SourceApp, it.SourceURL = appName, url
	a.mu.Unlock()
}

// watchForCopy cancels a selection translation when the user presses Cmd+C
// right after selecting, which means they meant to copy the text: the card
// that answered it goes too.
func (a *app) watchForCopy(it *item, text string) {
	go func() {
		before := mygo.Clipboard.ReadText()
		time.Sleep(450 * time.Millisecond)
		after := mygo.Clipboard.ReadText()
		if after == before || normalizeSpace(after) != normalizeSpace(text) {
			return
		}
		a.mu.Lock()
		cancel := a.cancels[it.ID]
		loading := it.Status == "loading"
		if loading {
			it.Status = "error"
			it.Err = ""
			it.Silent = true
		}
		a.mu.Unlock()
		if cancel != nil && loading {
			cancel()
		}
		if card := a.currentCard(); loading && card != nil && card.Item == it {
			a.closeResultCard()
		}
		a.refresh()
	}()
}

func normalizeSpace(s string) string { return strings.Join(strings.Fields(s), " ") }

// refresh redraws the window.
func (a *app) refresh() {
	if a.win != nil {
		a.win.Invalidate()
	}
	if w := a.cardWin.Load(); w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
}

// mainStreamEvery is how often a translation streaming into the card redraws
// the main window, which lists it too.
const mainStreamEvery = 200 * time.Millisecond

// refreshStreaming redraws for one streamed step of a translation the card
// shows. The card redraws every step; the main window, which draws the whole
// list on the same main thread and is usually not what the reader looks at,
// redraws a few times a second, and once more when the translation ends.
func (a *app) refreshStreaming() {
	if w := a.cardWin.Load(); w != nil && !w.IsDestroyed() {
		w.Invalidate()
	}
	if a.win != nil && a.mainRedrawDue(time.Now()) {
		a.win.Invalidate()
	}
}

// mainRedrawDue reports whether the main window is due a redraw for a
// translation streaming into the card, and if so notes that it got one.
func (a *app) mainRedrawDue(now time.Time) bool {
	last := a.mainDrawnAt.Load()
	return now.UnixNano()-last >= int64(mainStreamEvery) && a.mainDrawnAt.CompareAndSwap(last, now.UnixNano())
}

// dark reports whether the window draws in the dark palette.
func (a *app) dark(c *ui.Context) bool {
	switch a.themeMode {
	case 1:
		return false
	case 2:
		return true
	}
	return c.Theme().Dark
}

// themeName is the tooltip of the theme button.
func (a *app) themeName() string {
	switch a.themeMode {
	case 1:
		return "浅色（点击切换）"
	case 2:
		return "深色（点击切换）"
	}
	return "跟随系统（点击切换）"
}

// cancelAll stops every translation in flight.
func (a *app) cancelAll() {
	a.mu.Lock()
	cancels := a.cancels
	a.cancels = map[int64]context.CancelFunc{}
	a.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// cycleTheme moves light → dark → system.
func (a *app) cycleTheme() {
	a.themeMode = (a.themeMode + 1) % 3
	a.refresh()
}

func (a *app) setPinned(v bool) {
	a.pinned = v
	if a.win != nil {
		a.win.SetAlwaysOnTop(v)
	}
	a.refresh()
}

// togglePin pins or unpins the main window, as its shortcut does.
func (a *app) togglePin() {
	a.setPinned(!a.pinned)
	if a.pinned {
		a.announce("主窗口已置顶")
	} else {
		a.announce("主窗口已取消置顶")
	}
}

// setStatus shows a short message under the results.
func (a *app) setStatus(msg string) {
	a.mu.Lock()
	a.status = msg
	a.mu.Unlock()
	a.refresh()
}

// translateOnly reports whether the window shows translations alone: in 翻译
// the grammar is neither asked for nor drawn, even for a sentence the history
// kept with its grammar.
func (a *app) translateOnly() bool {
	return a.cfg.TranslateOnly()
}

// joinNonEmpty joins the parts that have text, for a line of meta information.
func joinNonEmpty(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

// selectTab switches the rail tab, reading the data that tab shows.
func (a *app) selectTab(i int) {
	a.stopRecording()
	a.tab = i
	switch i {
	case tabVocab:
		a.reloadVocab()
	case tabReading:
		a.reloadHistory()
	case tabStats:
		a.reloadStats()
	case tabSettings:
		a.settingsForm = a.formFromConfig()
	}
	a.refresh()
}

// currentPart is the card being streamed: the last one while it is still
// streaming, or a fresh one.
func currentPart(it *item) *cardPart {
	if n := len(it.cards); n > 0 && !it.cards[n-1].done {
		return it.cards[n-1]
	}
	part := &cardPart{}
	it.cards = append(it.cards, part)
	return part
}

// applyUpdate folds one streamed step into the sentence being shown.
func applyUpdate(s *Sentence, u StreamUpdate) {
	if u.HasEN {
		s.EN = u.EN
	}
	if u.HasZH {
		s.ZH = u.ZH
	}
	if u.HasMeta {
		if u.Structure != "" {
			s.Structure = u.Structure
		}
		if u.Tense != "" {
			s.Tense = u.Tense
		}
	}
	if len(u.Chunks) > 0 {
		if len(s.Analysis.Chunks) > u.ChunkIdx {
			s.Analysis.Chunks = s.Analysis.Chunks[:u.ChunkIdx]
		}
		s.Analysis.Chunks = append(s.Analysis.Chunks, u.Chunks...)
	}
	if u.PartialChunk != nil {
		// The piece being written takes the place after the ones that closed.
		if len(s.Analysis.Chunks) > u.ChunkIdx {
			s.Analysis.Chunks = s.Analysis.Chunks[:u.ChunkIdx]
		}
		s.Analysis.Chunks = append(s.Analysis.Chunks, *u.PartialChunk)
	}
	if u.HasTip {
		s.Tip = u.Tip
	}
}
