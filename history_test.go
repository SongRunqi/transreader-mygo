package main

import "testing"

// TestHistoryReadsThePythonDatabase checks that the history opens the SQLite
// file the Python version wrote.
func TestHistoryReadsThePythonDatabase(t *testing.T) {
	h, err := openHistory()
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer h.close()
	stats, err := h.stats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	t.Logf("translations=%d sentences=%d words=%d avg=%dms days=%d apps=%d",
		stats.Translations, stats.Sentences, stats.Words, stats.AvgMS, len(stats.ByDay), len(stats.TopApps))
	entries, err := h.recentTranslations(5)
	if err != nil {
		t.Fatalf("recent: %v", err)
	}
	for _, e := range entries {
		t.Logf("  %s %s %d sentences", e.Timestamp.Format("2006-01-02 15:04"), e.App, len(e.Sentences))
	}
}
