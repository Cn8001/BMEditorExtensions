package main

import (
	"encoding/json"
	"testing"
)

func TestNormalizeLSPChangeAddsFullDocumentRange(t *testing.T) {
	documents := make(map[string]string)
	open := []byte(`{"method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///test.asm","text":"mov rax, 1\n"}}}`)
	if _, err := normalizeLSPChange(open, documents); err != nil {
		t.Fatal(err)
	}

	change := []byte(`{"method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///test.asm","version":2},"contentChanges":[{"text":"mov rax, 2\n"}]}}`)
	normalized, err := normalizeLSPChange(change, documents)
	if err != nil {
		t.Fatal(err)
	}
	var message struct {
		Params struct {
			TextDocument struct {
				Version int `json:"version"`
			} `json:"textDocument"`
			ContentChanges []lspContentChange `json:"contentChanges"`
		} `json:"params"`
	}
	if err := json.Unmarshal(normalized, &message); err != nil {
		t.Fatal(err)
	}
	if got, want := message.Params.TextDocument.Version, 2; got != want {
		t.Fatalf("document version = %d, want %d", got, want)
	}
	if len(message.Params.ContentChanges) != 1 {
		t.Fatalf("change count = %d, want 1", len(message.Params.ContentChanges))
	}
	r := message.Params.ContentChanges[0].Range
	if r == nil || r.Start != (lspPosition{}) || r.End != (lspPosition{Line: 1}) {
		t.Fatalf("full-document range = %#v", r)
	}

	incremental := []byte(`{"method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///test.asm","version":3},"contentChanges":[{"range":{"start":{"line":0,"character":9},"end":{"line":0,"character":10}},"text":"3"}]}}`)
	if _, err := normalizeLSPChange(incremental, documents); err != nil {
		t.Fatal(err)
	}
	if got, want := documents["file:///test.asm"], "mov rax, 3\n"; got != want {
		t.Fatalf("tracked text = %q, want %q", got, want)
	}
}

func TestOffsetAtUsesUTF16Positions(t *testing.T) {
	text := "a😀b\n"
	if got, want := offsetAt(text, lspPosition{Character: 3}), len("a😀"); got != want {
		t.Fatalf("byte offset = %d, want %d", got, want)
	}
	if got, want := endPosition(text), (lspPosition{Line: 1}); got != want {
		t.Fatalf("end position = %#v, want %#v", got, want)
	}
}
