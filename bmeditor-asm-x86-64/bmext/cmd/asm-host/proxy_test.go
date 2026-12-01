package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

func frameOf(body string) string {
	return "Content-Length: " + strconv.Itoa(len(body)) + "\r\n\r\n" + body
}

func TestConfigOnlyWhenAssemblyOpens(t *testing.T) {
	root := t.TempDir()
	rootURI := "file://" + filepath.ToSlash(root)
	if !strings.HasPrefix(rootURI, "file:///") {
		rootURI = "file:///" + filepath.ToSlash(root)
	}
	config := filepath.Join(root, configName)
	session := frameOf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"rootUri":"`+rootURI+`"}}`) +
		frameOf(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"`+rootURI+`/main.c","text":""}}}`)
	if err := proxyLSP(strings.NewReader(session), io.Discard, ensureConfig); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		t.Fatalf("config written without an assembly file: %v", err)
	}
	session += frameOf(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":"` + rootURI + `/boot/start.asm","text":""}}}`)
	if err := proxyLSP(strings.NewReader(session), io.Discard, ensureConfig); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(config)
	if err != nil || string(data) != defaultConfig {
		t.Fatalf("config %q, %v", data, err)
	}
	// An existing config is kept.
	if err := os.WriteFile(config, []byte("[default_config]\nassembler = \"gas\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := proxyLSP(strings.NewReader(session), io.Discard, ensureConfig); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(config); !strings.Contains(string(data), "gas") {
		t.Fatalf("existing config replaced: %q", data)
	}
}

func TestConfigNotOutsideRoot(t *testing.T) {
	root := t.TempDir()
	other := t.TempDir()
	ensureConfig(root, filepath.Join(other, "x.asm"))
	if _, err := os.Stat(filepath.Join(root, configName)); !os.IsNotExist(err) {
		t.Fatal("config written for a file outside the project")
	}
}
