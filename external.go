package main

import (
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
	"transreader-go/modules/desktop"
)

// handleExternalURL translates the text of a transreader:// URL, which is how
// PopClip and other apps hand text over:
//
//	transreader://translate?text=...
func (a *app) handleExternalURL(raw string) {
	u, err := url.Parse(raw)
	if err != nil {
		return
	}
	text := strings.TrimSpace(u.Query().Get("text"))
	if text == "" {
		return
	}
	log.Printf("external translate via URL (%d chars)", len(text))
	if wordRe.MatchString(text) {
		a.lookUpWord(text, "PopClip", "")
		return
	}
	a.enqueue(text, "popclip")
}

// startHTTPServer serves the endpoint the PopClip extension posts to, on the
// port the Python version used, so the existing extension keeps working.
func (a *app) startHTTPServer() {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/translate", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var text string
		if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			var body struct {
				Text string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
				text = body.Text
			}
		} else {
			_ = r.ParseForm()
			text = r.FormValue("text")
		}
		text = strings.TrimSpace(text)
		if text == "" {
			http.Error(w, "empty text", http.StatusBadRequest)
			return
		}
		if wordRe.MatchString(text) {
			a.lookUpWord(text, "PopClip", "")
		} else {
			a.enqueue(text, "popclip")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/api/health", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	// /api/request-access asks the system for a permission, which adds the app
	// to the list in System Settings.
	mux.HandleFunc("/api/request-access", func(w http.ResponseWriter, r *http.Request) {
		if a.desktop == nil {
			http.Error(w, "native module unavailable", http.StatusServiceUnavailable)
			return
		}
		perm := desktop.Accessibility
		if r.URL.Query().Get("permission") == "screen" {
			perm = desktop.ScreenRecording
		}
		granted, err := a.desktop.RequestAccess(perm)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"granted": granted, "error": errString(err)})
	})

	// /api/demo streams a recorded translation, to show the streaming without
	// a provider.
	mux.HandleFunc("/api/demo", func(w http.ResponseWriter, r *http.Request) {
		a.startDemo()
		_, _ = w.Write([]byte("ok"))
	})

	// /api/guide opens the permission guide, for debugging and for scripts.
	mux.HandleFunc("/api/guide", func(w http.ResponseWriter, r *http.Request) {
		perm := desktop.Accessibility
		if r.URL.Query().Get("permission") == "screen" {
			perm = desktop.ScreenRecording
		}
		a.showPermissionGuideForced(perm, r.URL.Query().Get("force") == "1")
		_, _ = w.Write([]byte("ok"))
	})

	// /api/status tells why monitoring does or does not fire, for debugging
	// without a debugger.
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(a.statusReport())
	})
	addr := "127.0.0.1:" + itoa(a.cfg.Port)
	server := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); err != nil {
			log.Printf("本地接口未启动（端口 %d 可能被占用）：%v", a.cfg.Port, err)
		}
	}()
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [12]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
