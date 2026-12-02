package main

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// vocabEntry is one word of the vocabulary, in the same shape the Python
// version wrote to ~/.transreader/vocab.canvas.
type vocabEntry struct {
	Word    string `json:"word"`
	ZH      string `json:"zh"`
	Pos     string `json:"pos"`
	Meaning string `json:"meaning"`
	Context string `json:"context"`
	AddedAt string `json:"added_at"`
}

type vocabFile struct {
	Version int          `json:"version"`
	Words   []vocabEntry `json:"words"`
}

// vocab is the word list, read and written as the app changes it.
type vocab struct {
	mu   sync.Mutex
	path string
}

func newVocab(path string) *vocab { return &vocab{path: path} }

func (v *vocab) load() vocabFile {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.loadLocked()
}

func (v *vocab) loadLocked() vocabFile {
	data, err := os.ReadFile(v.path)
	if err != nil {
		return vocabFile{Version: 1}
	}
	var file vocabFile
	if json.Unmarshal(data, &file) != nil || file.Words == nil {
		return vocabFile{Version: 1}
	}
	return file
}

func (v *vocab) saveLocked(file vocabFile) error {
	file.Version = 1
	out, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(v.path, out, 0o644)
}

// add stores a word, keeping the first entry of a word already saved.
func (v *vocab) add(entry vocabEntry) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	file := v.loadLocked()
	word := strings.ToLower(strings.TrimSpace(entry.Word))
	if word == "" {
		return false, nil
	}
	for _, existing := range file.Words {
		if strings.ToLower(strings.TrimSpace(existing.Word)) == word {
			return false, nil
		}
	}
	if entry.AddedAt == "" {
		entry.AddedAt = time.Now().Format("2006-01-02T15:04:05")
	}
	file.Words = append(file.Words, entry)
	return true, v.saveLocked(file)
}

func (v *vocab) remove(word string) (bool, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	file := v.loadLocked()
	word = strings.ToLower(strings.TrimSpace(word))
	kept := file.Words[:0]
	removed := false
	for _, w := range file.Words {
		if strings.ToLower(strings.TrimSpace(w.Word)) == word {
			removed = true
			continue
		}
		kept = append(kept, w)
	}
	file.Words = kept
	if !removed {
		return false, nil
	}
	return true, v.saveLocked(file)
}

// list returns the words newest first.
func (v *vocab) list() []vocabEntry {
	file := v.load()
	words := file.Words
	sort.SliceStable(words, func(i, j int) bool { return words[i].AddedAt > words[j].AddedAt })
	return words
}
