package main

import (
	"testing"
	"time"
)

func TestParseStoredTime(t *testing.T) {
	local := time.Date(2026, 12, 1, 9, 30, 15, 0, time.Local)
	cases := []struct {
		in   any
		want time.Time
	}{
		{float64(local.Unix()), local},
		{local.Unix(), local},
		{float64(local.UnixMilli()), local},
		{local.UnixMilli(), local},
		{"2026-12-01T09:30:15", local},
		{"2026-12-01T09:30:15.123456", local.Add(123456 * time.Microsecond)},
		{"2026-12-01 09:30:15", local},
		{[]byte("2026-12-01 09:30:15"), local},
		{"2026-12-01T01:30:15Z", time.Date(2026, 12, 1, 1, 30, 15, 0, time.UTC)},
		{"2026-12-01T09:30:15+08:00", time.Date(2026, 12, 1, 1, 30, 15, 0, time.UTC)},
	}
	for _, c := range cases {
		if got := parseStoredTime(c.in); !got.Equal(c.want) {
			t.Errorf("parseStoredTime(%v) = %v, want %v", c.in, got, c.want)
		}
	}
	if got := parseStoredTime("not a time"); !got.IsZero() {
		t.Errorf("garbage parsed as %v", got)
	}
}

// TestTranslationsFilteredReadsOldRowsByTheirTime is the Reading tab showing
// rows of other days as today's: the Python version wrote some timestamps as
// ISO strings, which SQLite ranks above every number.
func TestTranslationsFilteredReadsOldRowsByTheirTime(t *testing.T) {
	store := tempHistory(t)
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.Local)
	old := today.AddDate(0, 0, -10)
	insert := func(ts any, text string) {
		t.Helper()
		if _, err := store.db.Exec(`INSERT INTO translations (timestamp, source_text, sentences) VALUES (?, ?, ?)`,
			ts, text, `[{"en":"`+text+`"}]`); err != nil {
			t.Fatal(err)
		}
	}
	insert(old.Add(9*time.Hour).Format("2006-01-02T15:04:05.000000"), "old iso")
	insert(old.Add(10*time.Hour).Format("2006-01-02 15:04:05"), "old spaced")
	insert(old.Add(11*time.Hour).UnixMilli(), "old millis")
	insert(float64(old.Add(12*time.Hour).Unix()), "old seconds")
	insert(today.Add(time.Minute).Format("2006-01-02T15:04:05"), "today iso")
	insert(float64(now.Unix()), "today seconds")

	rows, err := store.translationsFiltered(today, time.Time{}, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.SourceText)
	}
	if len(got) != 2 || got[0] != "today seconds" || got[1] != "today iso" {
		t.Fatalf("today = %q, want only today's two rows, newest first", got)
	}

	week, err := store.translationsFiltered(today.AddDate(0, 0, -6), time.Time{}, 1, "")
	if err != nil || len(week) != 1 || week[0].SourceText != "today seconds" {
		t.Fatalf("limit 1 = %+v, %v", week, err)
	}

	before, err := store.translationsFiltered(time.Time{}, today, 0, "")
	if err != nil || len(before) != 4 {
		t.Fatalf("before today = %d rows, %v; want the 4 old ones", len(before), err)
	}

	all, err := store.translationsFiltered(time.Time{}, time.Time{}, 200, "")
	if err != nil || len(all) != 6 {
		t.Fatalf("all = %d rows, %v", len(all), err)
	}
}

func TestCountWordLookupsReadsOldRowsByTheirTime(t *testing.T) {
	store := tempHistory(t)
	now := time.Now()
	old := now.AddDate(0, 0, -10)
	for _, ts := range []any{old.Format("2006-01-02T15:04:05"), float64(old.Unix()), now.Format("2006-01-02T15:04:05"), float64(now.Unix())} {
		if _, err := store.db.Exec(`INSERT INTO word_lookups (timestamp, word, result) VALUES (?, 'w', '{}')`, ts); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := store.countWordLookups(now.Add(-time.Hour)); err != nil || n != 2 {
		t.Fatalf("recent = %d, %v; want 2", n, err)
	}
}
