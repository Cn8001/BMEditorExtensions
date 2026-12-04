package lsp

import (
	"encoding/json"
	"strings"
	"unicode/utf16"
)

// doc is an open document as the editor last sent it, for a restarted
// clangd to open again.
type doc struct {
	Language string
	Version  int
	Text     string
	// parsed: clangd has published this document's diagnostics, so it
	// has built its syntax tree and answers semantic tokens at once.
	parsed bool
}

// docs are the open documents, by URI.
type docs map[string]*doc

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"` // UTF-16 code units
}

type rng struct {
	Start position `json:"start"`
	End   position `json:"end"`
}

// track reads a notification from the editor, and says whether it was about
// a document's text.
func (d docs) track(method string, params json.RawMessage) bool {
	var p struct {
		TextDocument struct {
			URI        string `json:"uri"`
			LanguageID string `json:"languageId"`
			Version    int    `json:"version"`
			Text       string `json:"text"`
		} `json:"textDocument"`
		ContentChanges []struct {
			Range *rng   `json:"range"`
			Text  string `json:"text"`
		} `json:"contentChanges"`
	}
	switch method {
	case "textDocument/didOpen", "textDocument/didChange", "textDocument/didClose":
	default:
		return false
	}
	if json.Unmarshal(params, &p) != nil {
		return true
	}
	td := p.TextDocument
	switch method {
	case "textDocument/didOpen":
		d[td.URI] = &doc{Language: td.LanguageID, Version: td.Version, Text: td.Text}
	case "textDocument/didClose":
		delete(d, td.URI)
	case "textDocument/didChange":
		cur, ok := d[td.URI]
		if !ok {
			return true
		}
		for _, c := range p.ContentChanges {
			if c.Range == nil {
				cur.Text = c.Text
				continue
			}
			start, end := offset(cur.Text, c.Range.Start), offset(cur.Text, c.Range.End)
			if end < start {
				end = start
			}
			cur.Text = cur.Text[:start] + c.Text + cur.Text[end:]
		}
		cur.Version = td.Version
	}
	return true
}

// offset is the byte offset of a position in text.
func offset(text string, pos position) int {
	lineStart := 0
	for range pos.Line {
		next := strings.IndexByte(text[lineStart:], '\n')
		if next < 0 {
			return len(text)
		}
		lineStart += next + 1
	}
	lineEnd := len(text)
	if next := strings.IndexByte(text[lineStart:], '\n'); next >= 0 {
		lineEnd = lineStart + next
	}
	units := 0
	for i, r := range text[lineStart:lineEnd] {
		if units >= pos.Character {
			return lineStart + i
		}
		units += len(utf16.Encode([]rune{r}))
	}
	return lineEnd
}
