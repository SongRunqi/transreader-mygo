package main

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// writingAssist rewrites the text the user is editing in another app: Chinese
// becomes English, English is corrected. The result is typed back in as it
// streams, so the user sees the sentence being written.
func (a *app) writingAssist() {
	if a.desktop == nil {
		a.setStatus("写作辅助需要" + nativeName)
		return
	}
	app, err := a.desktop.FocusedApp()
	if err != nil {
		log.Printf("writing assist: no frontmost app: %v", err)
		return
	}
	if !a.desktop.Trusted(desktopAccessibility) {
		a.setStatus("写作辅助需要辅助功能权限")
		return
	}

	// The keys of the shortcut are still down when this runs, and the target
	// app may be busy with them: wait for them to go up.
	for i := 0; i < 40 && a.desktop.ModifiersDown(); i++ {
		time.Sleep(50 * time.Millisecond)
	}

	target, err := a.desktop.FocusedTarget(app.PID)
	var text string
	wholeValue := false
	if err == nil {
		if t, err := target.Text(); err == nil {
			text, wholeValue = t.Value, t.WholeValue
		}
	}
	if strings.TrimSpace(text) == "" {
		// Nothing through the accessibility API: copy the selection
		// instead, and put back what the clipboard held.
		clipboardMu.Lock()
		restore := a.keepClipboard()
		if copied, err := a.desktop.CopySelection(app.PID); err == nil {
			text = copied
			restore()
		}
		clipboardMu.Unlock()
	}
	text = strings.TrimSpace(text)
	if text == "" {
		a.setStatus("没有读到可改写的文字")
		return
	}

	chinese := hasCJK(text)
	prompt := promptGrammarFix
	if chinese {
		prompt = promptZhEn
	}
	log.Printf("writing assist: %d chars from %s (chinese=%v whole=%v)", len(text), app.Name, chinese, wholeValue)

	ctx, cancel := context.WithTimeout(context.Background(), a.cfg.Timeout())
	defer cancel()

	printed := ""
	pasted := false
	replace := func(full string) {
		if full == "" || full == printed {
			return
		}
		if err == nil && target != nil && wholeValue {
			if target.Replace(full, true) == nil {
				printed = full
				return
			}
			// The accessibility API refused (Electron apps do): type instead.
			wholeValue = false
			_ = target.SelectAll()
		}
		if err == nil && target != nil {
			// Typing replaces the selection with the first character, then
			// appends: only the new part is sent.
			if strings.HasPrefix(full, printed) {
				_ = a.desktop.TypeText(app.PID, full[len(printed):])
				printed = full
				return
			}
		}
		if !pasted {
			// The paste goes through the clipboard: put back what it held
			// once the app has taken the text.
			// The lock is held until the clipboard is back.
			clipboardMu.Lock()
			restore := a.keepClipboard()
			_ = a.desktop.PasteText(app.PID, full)
			time.AfterFunc(pasteSettle, func() {
				restore()
				clipboardMu.Unlock()
			})
			pasted = true
			printed = full
		}
	}

	var fixed []Sentence
	err = translateStreamWith(ctx, a.cfg, a.client, text, prompt, func(u StreamUpdate) {
		switch {
		case u.Final != nil:
			fixed = append(fixed, *u.Final)
			replace(strings.TrimSpace(u.Final.EN))
		case u.HasEN:
			replace(strings.TrimSpace(u.EN))
		}
	})
	if err != nil {
		log.Printf("writing assist failed: %v", err)
		a.setStatus("写作辅助失败：" + err.Error())
	} else if !chinese && a.cfg.WritingReviewEnabled && a.store != nil && len(fixed) > 0 {
		// A grammar fix is evidence of what the reader gets wrong when writing,
		// which reading history cannot show.
		sources := splitSourceSentences(text)
		for i, s := range fixed {
			original := text
			if i < len(sources) {
				original = sources[i]
			}
			notes := make([]writingNote, 0, len(s.Analysis.Chunks))
			for _, ch := range s.Analysis.Chunks {
				notes = append(notes, writingNote{Type: ch.Role, To: ch.EN, Reason: ch.ZH})
			}
			if err := a.store.saveWritingReview(time.Now(), original, s.EN, notes, app.Name); err != nil {
				log.Printf("writing review: saving failed: %v", err)
			}
		}
	}
	if printed == "" && err == nil {
		a.setStatus("写作辅助没有返回内容")
	}
}

// translateClipboard translates the text on the clipboard, in the card at
// the pointer.
func (a *app) translateClipboard() {
	text := strings.TrimSpace(mygo.Clipboard.ReadText())
	if text == "" {
		a.announce("剪贴板里没有文字")
		return
	}
	a.answerAtPointer(text, "", "paste")
}

// captureTranslate asks for a screen region, reads its text with Vision and
// translates it in the card where the region ends, which is where the
// pointer let go of it.
func (a *app) captureTranslate() {
	if a.desktop == nil {
		a.setStatus("截图翻译需要" + nativeName)
		return
	}
	path := tempPNG("capture")
	a.setStatus("请框选要翻译的区域…")
	go func() {
		if err := a.desktop.ScreenCapture(path); err != nil {
			a.announce("已取消截图")
			return
		}
		text, err := a.desktop.OCRImage(path)
		if err != nil {
			a.announce("识别失败：" + err.Error())
			return
		}
		text = strings.TrimSpace(text)
		if text == "" {
			a.announce("没有识别到文字")
			return
		}
		log.Printf("capture: %d chars", len(text))
		a.answerAtPointer(text, "", "ocr")
	}()
}

// hasCJK reports whether text holds Chinese, Japanese or Korean characters.
func hasCJK(text string) bool {
	for _, r := range text {
		if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3040 && r <= 0x30FF) || (r >= 0xAC00 && r <= 0xD7AF) {
			return true
		}
	}
	return false
}
