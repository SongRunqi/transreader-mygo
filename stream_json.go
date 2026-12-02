package main

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// The model writes its JSON a piece at a time, so the window needs to read
// what is written so far: a string that may still be growing, the objects of
// a list that have closed, and the one being written.

// fieldDepth reports how deeply buf[pos] sits inside the sentence object: 0
// for the object's own fields, 1 inside its analysis, and so on. The array the
// model wraps its sentences in does not count, so the same reader serves a
// buffer that starts with "[" and one that starts with "{".
func fieldDepth(buf string, pos int) int {
	depth := 0
	started := false
	inStr, esc := false, false
	for i := 0; i < pos && i < len(buf); i++ {
		c := buf[i]
		if esc {
			esc = false
			continue
		}
		if inStr {
			if c == '\\' {
				esc = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		switch c {
		case '"':
			inStr = true
		case '{':
			if !started {
				started = true
				continue
			}
			depth++
		case '[':
			if started {
				depth++
			}
		case '}', ']':
			depth--
		}
	}
	return depth
}

// findStringField finds "field": "…" at the given depth and returns its value,
// escaped as it is written, and whether the closing quote is there yet.
func findStringField(buf, field string, wantDepth int) (string, bool, bool) {
	needle := `"` + field + `"`
	from := 0
	for {
		i := strings.Index(buf[from:], needle)
		if i < 0 {
			return "", false, false
		}
		i += from
		from = i + len(needle)
		if fieldDepth(buf, i) != wantDepth {
			continue
		}
		j := from
		for j < len(buf) && (buf[j] == ' ' || buf[j] == '\t' || buf[j] == '\n' || buf[j] == '\r') {
			j++
		}
		if j >= len(buf) {
			return "", false, false
		}
		if buf[j] != ':' {
			continue
		}
		j++
		for j < len(buf) && (buf[j] == ' ' || buf[j] == '\t' || buf[j] == '\n' || buf[j] == '\r') {
			j++
		}
		if j >= len(buf) {
			return "", false, false
		}
		if buf[j] != '"' {
			continue
		}
		start := j + 1
		k := start
		for k < len(buf) {
			if buf[k] == '\\' {
				k += 2
				continue
			}
			if buf[k] == '"' {
				return unescapeJSONString(buf[start:k]), true, true
			}
			k++
		}
		raw := buf[start:]
		if strings.HasSuffix(raw, "\\") {
			raw = raw[:len(raw)-1]
		}
		// The piece may end in the middle of a character: drop what is left of
		// it rather than showing a broken one.
		for len(raw) > 0 && !utf8.ValidString(raw) {
			raw = raw[:len(raw)-1]
		}
		return unescapeJSONString(raw), false, true
	}
}

// extractPartialString reads the top-level field of the sentence being written.
func extractPartialString(buf, field string) (*string, bool) {
	value, done, found := findStringField(buf, field, 0)
	if !found {
		return nil, false
	}
	return &value, done
}

// extractTopLevelString is extractPartialString, named for the mode that reads
// en and zh after the analysis: both are top-level either way.
func extractTopLevelString(buf, field string) (*string, bool) {
	return extractPartialString(buf, field)
}

// arraySpans finds the array that follows "key": [ and returns the spans of
// the objects that closed, and the start of the object still being written
// (or -1).
func arraySpans(buf, key string) ([][2]int, int) {
	var spans [][2]int
	needle := `"` + key + `"`
	i := strings.Index(buf, needle)
	if i < 0 {
		return nil, -1
	}
	j := i + len(needle)
	for j < len(buf) && (buf[j] == ' ' || buf[j] == '\t' || buf[j] == '\n' || buf[j] == '\r') {
		j++
	}
	if j >= len(buf) || buf[j] != ':' {
		return nil, -1
	}
	j++
	for j < len(buf) && (buf[j] == ' ' || buf[j] == '\t' || buf[j] == '\n' || buf[j] == '\r') {
		j++
	}
	if j >= len(buf) || buf[j] != '[' {
		return nil, -1
	}
	j++

	for j < len(buf) {
		switch buf[j] {
		case ' ', '\t', '\n', '\r', ',':
			j++
		case ']':
			return spans, -1
		case '{':
			start := j
			depth := 0
			inStr, esc := false, false
			closed := false
			for ; j < len(buf); j++ {
				c := buf[j]
				if esc {
					esc = false
					continue
				}
				if c == '\\' && inStr {
					esc = true
					continue
				}
				if c == '"' {
					inStr = !inStr
					continue
				}
				if inStr {
					continue
				}
				if c == '{' {
					depth++
				} else if c == '}' {
					depth--
					if depth == 0 {
						spans = append(spans, [2]int{start, j + 1})
						j++
						closed = true
						break
					}
				}
			}
			if !closed {
				return spans, start
			}
		default:
			j++
		}
	}
	return spans, -1
}

// extractChunks returns the tree pieces that closed and have not been
// reported yet, and the pieces after them.
func extractChunks(buf string, skip int) ([]Chunk, bool) {
	spans, openTail := arraySpans(buf, "chunks")
	if len(spans) <= skip {
		return nil, openTail >= 0
	}
	var out []Chunk
	for _, span := range spans[skip:] {
		var c Chunk
		if json.Unmarshal([]byte(buf[span[0]:span[1]]), &c) == nil {
			out = append(out, c)
		}
	}
	return out, openTail >= 0
}

// extractPartialChunk reads the piece being written, as far as it goes: its
// own fields, the children of a branch that closed, and the child being
// written inside it, however deep.
func extractPartialChunk(buf string, skip int) *Chunk {
	spans, openTail := arraySpans(buf, "chunks")
	if openTail < 0 || len(spans) > skip {
		return nil
	}
	return parseOpenObject(buf[openTail:])
}

// parseOpenObject reads an object that has not closed yet.
func parseOpenObject(buf string) *Chunk {
	c := Chunk{}
	got := false
	if role, _, ok := findStringField(buf, "role", 0); ok && role != "" {
		c.Role, got = role, true
	}
	if en, _, ok := findStringField(buf, "en", 0); ok && en != "" {
		c.EN, got = en, true
	}
	if zh, _, ok := findStringField(buf, "zh", 0); ok && zh != "" {
		c.ZH, got = zh, true
	}

	// A branch: its children that closed, then the one being written.
	spans, childOpen := arraySpans(buf, "children")
	for _, span := range spans {
		var child Chunk
		if json.Unmarshal([]byte(buf[span[0]:span[1]]), &child) == nil {
			c.Children = append(c.Children, child)
			got = true
		}
	}
	if childOpen >= 0 {
		if partialChild := parseOpenObject(buf[childOpen:]); partialChild != nil {
			c.Children = append(c.Children, *partialChild)
			got = true
		}
	}
	if !got {
		return nil
	}
	return &c
}

// partialChunkKey says what the piece being written holds, children and all,
// so that a branch which gains a child counts as a new step.
func partialChunkKey(c *Chunk) string {
	if c == nil {
		return ""
	}
	key := c.Role + "\x00" + c.EN + "\x00" + c.ZH + "\x00" + itoa(len(c.Children))
	if n := len(c.Children); n > 0 {
		key += "/" + partialChunkKey(&c.Children[n-1])
	}
	return key
}
