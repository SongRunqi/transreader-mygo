package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestReadingRange(t *testing.T) {
	now := time.Date(2026, 12, 21, 16, 27, 0, 0, time.Local)
	from, limit := readingRange(readingToday, now)
	if want := time.Date(2026, 12, 21, 0, 0, 0, 0, time.Local); !from.Equal(want) || limit != 0 {
		t.Fatalf("today = %v %d", from, limit)
	}
	from, _ = readingRange(readingWeek, now)
	if want := time.Date(2026, 12, 15, 0, 0, 0, 0, time.Local); !from.Equal(want) {
		t.Fatalf("week = %v", from)
	}
	from, limit = readingRange(readingAll, now)
	if !from.IsZero() || limit != readingAllLimit {
		t.Fatalf("all = %v %d", from, limit)
	}
}

func TestSplitKeepSpacesGivesTheTextBack(t *testing.T) {
	for _, s := range []string{"", "one", "Could you  take a look?", " lead and trail ", "a\tb\nc"} {
		if got := strings.Join(splitKeepSpaces(s), ""); got != s {
			t.Fatalf("%q came back as %q", s, got)
		}
	}
}

func TestReadingSpansMarkVocabularyWords(t *testing.T) {
	pal := paletteFor(false)
	spans, marked := readingSpans(pal, "Attention has become essential, they say.", map[string]bool{"essential": true})
	if !marked {
		t.Fatal("essential was not marked")
	}
	var text strings.Builder
	var dotted []string
	for _, s := range spans {
		text.WriteString(s.Text)
		if s.DottedUnderline {
			dotted = append(dotted, s.Text)
		}
	}
	if text.String() != "Attention has become essential, they say." {
		t.Fatalf("text = %q", text.String())
	}
	if len(dotted) != 1 || dotted[0] != "essential," {
		t.Fatalf("dotted = %q", dotted)
	}
	if _, marked := readingSpans(pal, "Nothing here.", map[string]bool{"essential": true}); marked {
		t.Fatal("a sentence without vocabulary words was marked")
	}
}

func TestReadingCardsCountGrammarPoints(t *testing.T) {
	rows := []translationRow{
		{ID: 2, Sentences: []Sentence{{EN: "She had not expected the letter to arrive.", Structure: "主谓宾补", Tense: "过去完成时", Tip: "不定式作宾语补足语"}}},
		{ID: 1, Sentences: []Sentence{{EN: " "}, {EN: "The bridge will be rebuilt.", Tense: "一般将来时", Structure: "被动语态"}}},
	}
	cards, counts := readingCards(rows)
	if len(cards) != 2 {
		t.Fatalf("cards = %d, want the two sentences with English", len(cards))
	}
	if cards[1].key != (reviewKey{1, 1}) {
		t.Fatalf("second card key = %+v, want its place in its translation", cards[1].key)
	}
	for _, k := range []string{"tense_past_perfect", "nonfinite_infinitive", "passive_voice", "tense_future"} {
		if counts[k] != 1 {
			t.Fatalf("count of %s = %d (all: %v)", k, counts[k], counts)
		}
	}
}

func TestReadingWhere(t *testing.T) {
	now := time.Date(2026, 12, 21, 16, 0, 0, 0, time.Local)
	row := &translationRow{App: "Safari", URL: "https://www.arxiv.org/abs/1", At: time.Date(2026, 12, 21, 15, 42, 0, 0, time.Local)}
	if got := readingWhere(row, now); got != "arxiv.org · 15:42" {
		t.Fatalf("got %q", got)
	}
	row = &translationRow{App: "Slack", At: time.Date(2026, 12, 20, 20, 15, 0, 0, time.Local)}
	if got := readingWhere(row, now); got != "Slack · 12-20 20:15" {
		t.Fatalf("got %q", got)
	}
}

func TestReviewMarksRoundTrip(t *testing.T) {
	store := tempHistory(t)
	k := reviewKey{ID: 7, Idx: 1}
	if err := store.setReviewMark(k, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	// Marking twice keeps one mark.
	if err := store.setReviewMark(k, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	marks, err := store.reviewMarks()
	if err != nil || len(marks) != 1 || !marks[k] {
		t.Fatalf("marks = %v, %v", marks, err)
	}
	if err := store.setReviewMark(k, false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if marks, _ := store.reviewMarks(); len(marks) != 0 {
		t.Fatalf("marks after removing = %v", marks)
	}
}

func TestCountWordLookups(t *testing.T) {
	store := tempHistory(t)
	now := time.Now()
	for _, at := range []time.Time{now.Add(-48 * time.Hour), now} {
		if err := store.saveWordLookup(at, wordResult{Word: "essential"}, "Safari", ""); err != nil {
			t.Fatal(err)
		}
	}
	if n, err := store.countWordLookups(time.Time{}); err != nil || n != 2 {
		t.Fatalf("all = %d, %v", n, err)
	}
	if n, err := store.countWordLookups(now.Add(-time.Hour)); err != nil || n != 1 {
		t.Fatalf("recent = %d, %v", n, err)
	}
}

func TestReadingViewHidesChineseUntilClicked(t *testing.T) {
	a := newTestApp()
	a.reading.rows = []translationRow{{
		ID: 3, App: "Safari", URL: "https://arxiv.org/abs/1", At: time.Now(),
		Sentences: []Sentence{{
			EN: "The bridge will be rebuilt.", ZH: "这座桥将被重建。",
			Structure: "被动语态", Tense: "一般将来时", Tip: "will be done 是将来时的被动。",
			Analysis: struct {
				Chunks []Chunk `json:"chunks"`
			}{Chunks: []Chunk{{Role: "主语", EN: "The bridge", ZH: "这座桥"}, {Role: "谓语", EN: "will be rebuilt", ZH: "将被重新建造"}}},
		}},
	}}
	a.tab = tabReading
	tt := ui.NewTester(a.view, 900, 700)
	if tt.HasText("这座桥将被重建。") || !tt.HasText("先自己想一想，点一下看译文") {
		t.Fatalf("the Chinese is not hidden: %q", tt.Texts())
	}
	if err := tt.Click("先自己想一想，点一下看译文"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("这座桥将被重建。") {
		t.Fatalf("clicking did not show the Chinese: %q", tt.Texts())
	}
	if tt.HasText("将被重新建造") {
		t.Fatal("the grammar tree shows before it is opened")
	}
	if err := tt.Click("语法结构"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("将被重新建造") || !tt.HasText("will be done 是将来时的被动。") {
		t.Fatalf("opening the grammar did not show the tree and tip: %q", tt.Texts())
	}
	if !tt.HasText("被动语态") || !tt.HasText("arxiv.org · "+a.reading.rows[0].At.Format("15:04")) {
		t.Fatalf("tags or source missing: %q", tt.Texts())
	}
}
