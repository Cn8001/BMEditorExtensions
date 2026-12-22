package lsp

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"bmeditor-python/internal/testkit"
)

// An import with types but no package, one with neither, one whose package
// nobody knows, and one of the project's own.
func TestInstallFixes(t *testing.T) {
	t.Parallel()
	kit := testkit.Tools(t)
	if _, err := kit.Servers(testkit.Context(t), testkit.Quiet); err != nil {
		t.Fatal(err)
	}
	root, o := real(t, nil)
	text := "import yaml\nimport numpy.linalg\nimport acme_x.y\nfrom .gone import z\nprint(yaml, numpy, acme_x, z)\n"
	testkit.Write(t, root, map[string]string{"a.py": text})
	e := connect(t, root, o)
	uri := "file://" + filepath.ToSlash(filepath.Join(root, "a.py"))
	e.open(uri, text)
	var pub published
	e.wait("the missing imports", func(m message) bool {
		if m.Method != "textDocument/publishDiagnostics" || !strings.Contains(string(m.Params), "could not be resolved") {
			return false
		}
		_ = json.Unmarshal(m.Params, &pub)
		return true
	})
	type action struct {
		Title   string
		Command struct {
			Command   string
			Arguments []wanted
		}
	}
	ask := func(only string) (out []action) {
		var got []json.RawMessage
		e.request("textDocument/codeAction", map[string]any{"textDocument": map[string]any{"uri": uri}, "range": rng{position{0, 7}, position{0, 9}},
			"context": map[string]any{"diagnostics": pub.Diagnostics, "only": []string{only}}}, &got)
		for _, raw := range got {
			if strings.Contains(string(raw), installCommand) {
				var a action
				_ = json.Unmarshal(raw, &a)
				out = append(out, a)
			}
		}
		return out
	}
	list := ask("quickfix")
	titles := []string{}
	for _, a := range list {
		titles = append(titles, a.Title)
	}
	slices.Sort(titles)
	if !slices.Equal(titles, []string{"Install PyYAML", "Install a package for acme_x.y…", "Install numpy"}) {
		t.Fatalf("%q from %s", titles, pub.Diagnostics)
	}
	if n := len(ask("refactor")); n != 0 {
		t.Errorf("%d installs among the refactorings", n)
	}
	// The notification comes before the answer, so the request is sent bare.
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 9999, "method": "workspace/executeCommand",
		"params": map[string]any{"command": installCommand, "arguments": list[0].Command.Arguments}})
	_ = e.w.Write(b)
	m := e.wait("the install notification", func(m message) bool { return m.Method == InstallMethod })
	var w wanted
	if _ = json.Unmarshal(m.Params, &w); w != list[0].Command.Arguments[0] || w.Module == "" {
		t.Errorf("notified %s", m.Params)
	}
	e.wait("its answer", func(m message) bool { return string(m.ID) == "9999" && m.Error == nil })
}

func TestExplainsAMissingEnvironment(t *testing.T) {
	if got := explain("venv .venv subdirectory not found in venv path /w."); !strings.Contains(got, "not there yet") {
		t.Error(got)
	}
	if got := explain("other"); got != "other" {
		t.Error(got)
	}
}
