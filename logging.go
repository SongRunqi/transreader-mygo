package main

import (
	"io"
	"log"
	"os"
	"path/filepath"

	"transreader-go/internal/config"
)

// setupLogging writes the app's log to ~/.transreader/app.log, as the Python
// version did, and keeps it under a few megabytes.
func setupLogging() {
	path := filepath.Join(config.Dir(), "app.log")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	if info, err := os.Stat(path); err == nil && info.Size() > 4<<20 {
		_ = os.Remove(path)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, f))
	log.SetFlags(log.LstdFlags | log.Lmicroseconds)
}
