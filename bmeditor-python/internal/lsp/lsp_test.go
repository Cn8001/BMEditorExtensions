package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bmeditor-python/internal/frame"
	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/testkit"
	"bmeditor-python/internal/tools"
)

// editor is the editor's side of a relay.
type editor struct {
	t    *testing.T
	w    *frame.Writer
	in   io.Closer
	msgs chan message
	kept []message
	next int
	done chan error
}

func connect(t *testing.T, root string, o options) *editor {
	t.Helper()
	er, rw := io.Pipe()
	rr, ew := io.Pipe()
	e := &editor{t: t, w: frame.NewWriter(ew), in: ew, msgs: make(chan message, 1000), done: make(chan error, 1)}
	first, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": map[string]any{
		"rootUri": "file://" + filepath.ToSlash(root),
		"capabilities": map[string]any{
			"workspace":    map[string]any{"applyEdit": true, "semanticTokens": map[string]any{"refreshSupport": true}},
			"textDocument": map[string]any{"diagnostic": map[string]any{}, "publishDiagnostics": map[string]any{"tagSupport": map[string]any{"valueSet": []int{1, 2}}}, "codeAction": map[string]any{"dataSupport": true, "resolveSupport": map[string]any{"properties": []string{"edit"}}, "codeActionLiteralSupport": map[string]any{"codeActionKind": map[string]any{"valueSet": []string{"quickfix"}}}}},
		}}})
	go func() { e.done <- serve(bufio.NewReader(rr), frame.NewWriter(rw), first, o) }()
	go func() {
		br := bufio.NewReader(er)
		for {
			b, err := frame.Read(br)
			if err != nil {
				return
			}
			e.msgs <- parse(b)
		}
	}()
	t.Cleanup(func() {
		ew.Close()
		select {
		case <-e.done:
		case <-time.After(10 * time.Second):
			t.Error("the relay did not end")
		}
	})
	return e
}

func (e *editor) wait(what string, ok func(message) bool) message {
	e.t.Helper()
	for i, m := range e.kept {
		if ok(m) {
			e.kept = append(e.kept[:i:i], e.kept[i+1:]...)
			return m
		}
	}
	end := time.After(25 * time.Second)
	for {
		select {
		case m := <-e.msgs:
			if ok(m) {
				return m
			}
			e.kept = append(e.kept, m)
		case <-end:
			e.t.Fatalf("no %s", what)
		}
	}
}

func (e *editor) notify(method string, params any) {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
	_ = e.w.Write(b)
}

func (e *editor) request(method string, params any, into any) {
	e.t.Helper()
	e.next++
	id, _ := json.Marshal(e.next)
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": e.next, "method": method, "params": params})
	_ = e.w.Write(b)
	m := e.wait("answer to "+method, func(m message) bool { return m.Method == "" && string(m.ID) == string(id) })
	if m.Error != nil {
		e.t.Fatalf("%s: %s", method, m.Error)
	}
	if into != nil {
		if err := json.Unmarshal(m.Result, into); err != nil {
			e.t.Fatalf("%s: %v in %s", method, err, m.Result)
		}
	}
}

func (e *editor) open(uri, text string) {
	e.notify("textDocument/didOpen", map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "python", "version": 1, "text": text}})
}

const source = `import os
import json
from pathlib import Path

def greet(name: str) -> str:
    return "hi " + name

greet(42)
x   =  json.dumps( {} )
Path(".").exi
`

func real(t *testing.T, change func(*settings.Settings)) (string, options) {
	kit := testkit.Tools(t)
	root := t.TempDir()
	i := testkit.Venv(t, root)
	s := settings.Defaults()
	if change != nil {
		change(&s)
	}
	return root, options{
		log:       testLog{t},
		config:    func(context.Context) config { return config{Settings: s, Root: root, Python: i.Path} },
		installed: func(config) bool { return kit.FindServers() != "" },
		servers: func(ctx context.Context, _ config, p tools.Progress) (servers, error) {
			dir, err := kit.Servers(ctx, p)
			return servers{types: []string{tools.Bin(dir, "basedpyright-langserver"), "--stdio"}, ruff: tools.Bin(dir, "ruff")}, err
		},
	}
}

type testLog struct{ t *testing.T }

func (l testLog) Write(b []byte) (int, error) { os.Stderr.Write(b); return len(b), nil }

func TestRealServers(t *testing.T) {
	t.Parallel()
	kit := testkit.Tools(t)
	if _, err := kit.Servers(testkit.Context(t), testkit.Quiet); err != nil {
		t.Fatal(err)
	}
	root, o := real(t, func(s *settings.Settings) { s.Organize, s.TypeChecking = true, "standard" })
	testkit.Write(t, root, map[string]string{"a.py": source})
	e := connect(t, root, o)
	uri := "file://" + filepath.ToSlash(filepath.Join(root, "a.py"))
	doc := map[string]any{"uri": uri}
	e.open(uri, source)

	var got string
	e.wait("both servers' diagnostics", func(m message) bool {
		if m.Method != "textDocument/publishDiagnostics" {
			return false
		}
		got = string(m.Params)
		return strings.Contains(got, "reportArgumentType") && strings.Contains(got, "F401")
	})
	if strings.Contains(got, "reportUnusedImport") {
		t.Errorf("the unused import is reported twice: %s", got)
	}
	var pub published
	_ = json.Unmarshal([]byte(got), &pub)
	unused := []json.RawMessage{}
	for _, d := range pub.Diagnostics {
		if strings.Contains(string(d), "F401") {
			unused = append(unused, d)
		}
	}

	var list struct {
		Items []struct {
			Label string `json:"label"`
		} `json:"items"`
	}
	e.request("textDocument/completion", map[string]any{"textDocument": doc, "position": position{9, 13}}, &list)
	found := false
	for _, it := range list.Items {
		found = found || it.Label == "exists"
	}
	if !found {
		t.Errorf("no exists in %d completions", len(list.Items))
	}

	var hover json.RawMessage
	e.request("textDocument/hover", map[string]any{"textDocument": doc, "position": position{7, 1}}, &hover)
	if !strings.Contains(string(hover), "name: str") {
		t.Errorf("hover: %s", hover)
	}

	var actions []map[string]any
	e.request("textDocument/codeAction", map[string]any{"textDocument": doc, "range": rng{position{0, 7}, position{0, 9}},
		"context": map[string]any{"diagnostics": unused, "only": []string{"quickfix"}}}, &actions)
	fixed := false
	for _, a := range actions {
		if title, _ := a["title"].(string); strings.Contains(title, "unused import") {
			var res map[string]any
			e.request("codeAction/resolve", a, &res)
			fixed = res["edit"] != nil
		}
	}
	if !fixed {
		t.Errorf("no Ruff fix that resolves: %v", actions)
	}

	var es []textEdit
	e.request("textDocument/formatting", map[string]any{"textDocument": doc}, &es)
	if out := apply(source, es); !strings.Contains(out, "x = json.dumps({})") || !strings.HasPrefix(out, "import json\nimport os\n") {
		t.Errorf("formatted:\n%s", out)
	}

	var tokens struct {
		Data []int `json:"data"`
	}
	e.request("textDocument/semanticTokens/full", map[string]any{"textDocument": doc}, &tokens)
	if len(tokens.Data) == 0 {
		t.Error("no semantic tokens")
	}

	// A change, then a restart: the servers get the text as it is now.
	e.notify("textDocument/didChange", map[string]any{"textDocument": map[string]any{"uri": uri, "version": 2},
		"contentChanges": []any{map[string]any{"range": rng{position{7, 6}, position{7, 8}}, "text": `"é"`}}})
	e.request(RestartMethod, nil, nil)
	e.request("textDocument/hover", map[string]any{"textDocument": doc, "position": position{7, 1}}, &hover)
	if !strings.Contains(string(hover), "name: str") {
		t.Errorf("hover after a restart: %s", hover)
	}
	e.wait("diagnostics of the changed text", func(m message) bool {
		p := string(m.Params)
		return m.Method == "textDocument/publishDiagnostics" && strings.Contains(p, "reportAttributeAccessIssue") && !strings.Contains(p, "reportArgumentType")
	})
}

func apply(text string, es []textEdit) string {
	for i := len(es) - 1; i >= 0; i-- {
		a, b := offset(text, es[i].Range.Start), offset(text, es[i].Range.End)
		text = text[:a] + es[i].NewText + text[b:]
	}
	return text
}

func TestEdits(t *testing.T) {
	for _, c := range [][2]string{
		{"", "a\n"}, {"a", "a\n"}, {"a\n", ""}, {"a\nb\nc\n", "a\nx\nc\n"}, {"a\nb\nc", "b\nc\nd"},
		{"é b\n\n\nz", "é b\nz\n"}, {"1\n2\n3\n4\n5\n", "1\n3\nx\n5\ny\n"}, {"same\n", "same\n"},
	} {
		if got := apply(c[0], edits(c[0], c[1])); got != c[1] {
			t.Errorf("%q to %q: got %q", c[0], c[1], got)
		}
	}
	if es := edits("a\nb\nc\nd\ne\n", "a\nB\nc\nD\ne\n"); len(es) != 2 {
		t.Errorf("lines between two changes are replaced: %v", es)
	}
}

func TestMergeKeepsWhatOnlyOneSays(t *testing.T) {
	raw := func(s string) []json.RawMessage {
		var out []json.RawMessage
		if err := json.Unmarshal([]byte(s), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	types := raw(`[{"range":{"start":{"line":0}},"tags":[1],"code":"reportUnusedImport"},{"range":{"start":{"line":4}},"tags":[1]},{"range":{"start":{"line":0}},"code":"reportMissingImports"}]`)
	ruff := raw(`[{"range":{"start":{"line":0}},"code":"F401"}]`)
	if got := merge(types, ruff); len(got) != 3 {
		t.Errorf("merged to %d: %s", len(got), got)
	}
}

// The editor gives up on initialize after seconds; an install takes longer.
func TestAnswersWhileInstalling(t *testing.T) {
	release := make(chan struct{})
	o := options{log: io.Discard, config: func(context.Context) config { return config{Settings: settings.Defaults()} },
		installed: func(config) bool { return false },
		servers: func(_ context.Context, _ config, p tools.Progress) (servers, error) {
			p("Downloading", 10)
			<-release
			return servers{}, os.ErrNotExist
		}}
	e := connect(t, t.TempDir(), o)
	e.wait("initialize's answer", func(m message) bool {
		return string(m.ID) == "0" && strings.Contains(string(m.Result), "completionProvider")
	})
	e.wait("progress", func(m message) bool { return strings.Contains(string(m.Params), "Downloading (10%)") })
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 9, "method": "textDocument/hover", "params": map[string]any{}})
	_ = e.w.Write(b)
	e.wait("a refusal", func(m message) bool {
		return string(m.ID) == "9" && strings.Contains(string(m.Error), "being installed")
	})
	close(release)
	e.wait("the failure", func(m message) bool {
		return m.Method == "window/showMessage" && strings.Contains(string(m.Params), "could not be installed")
	})
	e.request("shutdown", nil, nil)
}
