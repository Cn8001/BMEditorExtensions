package lsp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bmeditor-c/internal/providers"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

// These run the real clangd, when it is installed, on the fixtures: what
// the editor relies on, end to end. CI installs clangd (ci/deps.sh).

func uri(path string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// session copies a fixture (clangd's index goes in the project), writes its
// database, and starts the relay with the real clangd.
func session(t *testing.T, fixture string, files map[string]string) (*editor, string) {
	t.Helper()
	bin := toolchain.Clangd("")
	if bin == "" {
		t.Skip("clangd is not installed")
	}
	root := filepath.Join(t.TempDir(), "project")
	if fixture != "" {
		src, _ := filepath.Abs(filepath.Join("..", "..", "testdata", fixture))
		if err := os.CopyFS(root, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := settings.Defaults()
	ws, p, err := providers.Open(context.Background(), root, s)
	if err != nil {
		t.Fatal(err)
	}
	dir, _, err := providers.Regenerate(context.Background(), p, ws, s, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	launch := func() (*exec.Cmd, error) {
		cmd := exec.Command(bin, Args(s, dir, drivers(dir))...)
		cmd.Dir = root
		return cmd, nil
	}
	first := fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"processId":null,"rootUri":%q,"capabilities":{"textDocument":{"completion":{"completionItem":{"snippetSupport":true}},"publishDiagnostics":{},"semanticTokens":{"requests":{"full":true},"tokenTypes":[],"tokenModifiers":[],"formats":["relative"]}},"workspace":{"semanticTokens":{"refreshSupport":true}}}}}`, uri(root))
	e := openWith(t, options{launch: launch, inactive: true}, first)
	t.Cleanup(func() {
		e.send(`{"jsonrpc":"2.0","id":"bye","method":"shutdown"}`)
		e.send(`{"jsonrpc":"2.0","method":"exit"}`)
	})
	return e, root
}

// waitFor reads up to a notification of method about file. The others it
// reads are kept for a later waitFor: clangd sends them in no fixed order.
func (e *editor) waitFor(method, file string) map[string]any {
	e.t.Helper()
	about := func(m map[string]any) map[string]any {
		if m["method"] != method {
			return nil
		}
		params, _ := m["params"].(map[string]any)
		doc, _ := params["textDocument"].(map[string]any)
		if params["uri"] == uri(file) || (doc != nil && doc["uri"] == uri(file)) {
			return params
		}
		return nil
	}
	for i, m := range e.held {
		if params := about(m); params != nil {
			e.held = append(e.held[:i], e.held[i+1:]...)
			return params
		}
	}
	deadline := time.After(60 * time.Second)
	for {
		select {
		case m, ok := <-e.msgs:
			if !ok {
				e.t.Fatalf("the relay closed waiting for %s; log:\n%s", method, e.log.String())
			}
			if params := about(m); params != nil {
				return params
			}
			if _, ok := m["method"]; ok {
				e.held = append(e.held, m)
			}
		case <-deadline:
			e.t.Fatalf("no %s for %s; log:\n%s", method, file, e.log.String())
		}
	}
}

func (e *editor) openFile(path, lang string) {
	e.t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	e.send(didOpen(uri(path), lang, string(text)))
}

func request(id int, method, file string, line, char int) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":{"textDocument":{"uri":%q},"position":{"line":%d,"character":%d}}}`, id, method, uri(file), line, char)
}

func errorsIn(diagnostics map[string]any) []string {
	var out []string
	list, _ := diagnostics["diagnostics"].([]any)
	for _, d := range list {
		d := d.(map[string]any)
		if d["severity"] == float64(1) {
			out = append(out, fmt.Sprint(d["message"]))
		}
	}
	return out
}

func TestClangd_ASolutionsSourceEndToEnd(t *testing.T) {
	// Arrange
	e, root := session(t, "vs-solution", nil)
	init := e.start()
	main := filepath.Join(root, "Game", "src", "main.cpp")
	player := filepath.Join(root, "Game", "src", "player.cpp")

	// Act
	e.openFile(main, "cpp")
	inactive := e.waitFor("textDocument/inactiveRegions", main)
	diagnostics := e.waitFor("textDocument/publishDiagnostics", main)
	completion, _ := e.await2(2, request(2, "textDocument/completion", main, 10, 6))
	hover, _ := e.await2(3, request(3, "textDocument/hover", main, 9, 3))
	definition, _ := e.await2(4, request(4, "textDocument/definition", main, 10, 7))
	other, _ := e.await2(5, fmt.Sprintf(`{"jsonrpc":"2.0","id":5,"method":"textDocument/switchSourceHeader","params":{"uri":%q}}`, uri(player)))
	symbols, _ := e.await2(6, fmt.Sprintf(`{"jsonrpc":"2.0","id":6,"method":"textDocument/documentSymbol","params":{"textDocument":{"uri":%q}}}`, uri(main)))
	format, _ := e.await2(7, fmt.Sprintf(`{"jsonrpc":"2.0","id":7,"method":"textDocument/formatting","params":{"textDocument":{"uri":%q},"options":{"tabSize":2,"insertSpaces":true}}}`, uri(main)))

	// Assert
	caps := result(t, init)["capabilities"].(map[string]any)
	if caps["completionProvider"] == nil || caps["documentFormattingProvider"] == nil {
		t.Fatalf("capabilities %v", caps)
	}
	inside := false
	for _, r := range inactive["regions"].([]any) {
		start := r.(map[string]any)["start"].(map[string]any)["line"].(float64)
		end := r.(map[string]any)["end"].(map[string]any)["line"].(float64)
		inside = inside || (start <= 5 && 5 <= end)
	}
	if !inside {
		t.Errorf("#if 0 is not inactive: %v", inactive["regions"])
	}
	if errs := errorsIn(diagnostics); len(errs) > 0 {
		t.Errorf("the solution's include folders did not reach clangd: %q", errs)
	}
	completes(t, completion, 10, 6, "hurt", "health")
	if !strings.Contains(fmt.Sprint(hover["result"]), "Player") {
		t.Errorf("hover %v", hover["result"])
	}
	// F12 on a member goes to its body in player.cpp once the background
	// index has it, to its declaration in player.h before.
	if d := fmt.Sprint(definition["result"]); !strings.Contains(d, "player.cpp") && !strings.Contains(d, "player.h") {
		t.Errorf("definition %v", definition["result"])
	}
	if !strings.HasSuffix(fmt.Sprint(other["result"]), "player.h") {
		t.Errorf("switchSourceHeader %v", other["result"])
	}
	if !strings.Contains(fmt.Sprint(symbols["result"]), "main") {
		t.Errorf("documentSymbol %v", symbols["result"])
	}
	if _, ok := format["result"].([]any); !ok {
		t.Errorf("formatting %v", format)
	}
}

// completes checks what the editor's completion relies on: every edit is on
// the cursor's line, starting at or before it, so the list sits under the
// word being typed.
func completes(t *testing.T, answer map[string]any, line, char int, want ...string) {
	t.Helper()
	raw, _ := json.Marshal(answer["result"])
	var list struct {
		Items []struct {
			Label      string `json:"label"`
			FilterText string `json:"filterText"`
			TextEdit   *struct {
				Range rng `json:"range"`
			} `json:"textEdit"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list.Items) == 0 {
		t.Fatalf("completion %s", raw)
	}
	names := map[string]bool{}
	for _, it := range list.Items {
		names[strings.TrimSpace(or(it.FilterText, it.Label))] = true
		if e := it.TextEdit; e != nil {
			if e.Range.Start.Line != line || e.Range.End.Line != line || e.Range.Start.Character > char {
				t.Errorf("%q edits %+v, away from %d:%d", it.Label, e.Range, line, char)
			}
		}
	}
	for _, w := range want {
		if !names[w] {
			t.Errorf("no %q in %v", w, names)
		}
	}
}

func TestClangd_AHeaderOfACFolderIsC(t *testing.T) {
	// Arrange: new is a name in C, a keyword in C++.
	e, root := session(t, "", map[string]string{
		"main.c":  "#include \"shape.h\"\nint main(void) { return area(new); }\n",
		"shape.h": "static int new = 2;\nint area(int side);\n",
	})
	e.start()
	header := filepath.Join(root, "shape.h")

	// Act: the editor opens .h as a header of either language.
	e.openFile(header, "c-header")
	diagnostics := e.waitFor("textDocument/publishDiagnostics", header)

	// Assert
	if errs := errorsIn(diagnostics); len(errs) > 0 {
		t.Fatalf("the header was read as C++: %q", errs)
	}
}

// refresh reads up to the relay's request to ask for semantic tokens again.
func (e *editor) refresh() map[string]any {
	e.t.Helper()
	for i, m := range e.held {
		if m["method"] == "workspace/semanticTokens/refresh" {
			e.held = append(e.held[:i], e.held[i+1:]...)
			return m
		}
	}
	deadline := time.After(60 * time.Second)
	for {
		select {
		case m, ok := <-e.msgs:
			if !ok {
				e.t.Fatal("the relay closed waiting for a refresh")
			}
			if m["method"] == "workspace/semanticTokens/refresh" {
				return m
			}
			if _, ok := m["method"]; ok {
				e.held = append(e.held, m)
			}
		case <-deadline:
			e.t.Fatal("no semantic tokens refresh")
		}
	}
}

func TestClangd_IncludeNamesAndAMethodsColour(t *testing.T) {
	// Arrange
	e, root := session(t, "", map[string]string{
		"main.cpp":    "#include \"inc/\nclass AShard { public: void OnTick(); };\nvoid AShard::OnTick() {}\n",
		"inc/thing.h": "",
		"inc/sub/x.h": "",
	})
	init := e.start()
	main := filepath.Join(root, "main.cpp")

	// Act
	e.openFile(main, "cpp")
	e.waitFor("textDocument/publishDiagnostics", main)
	refresh := e.refresh()
	completion, _ := e.await2(2, request(2, "textDocument/completion", main, 0, 14))
	tokens, _ := e.await2(3, fmt.Sprintf(`{"jsonrpc":"2.0","id":3,"method":"textDocument/semanticTokens/full","params":{"textDocument":{"uri":%q}}}`, uri(main)))

	// Assert
	if refresh["id"] == nil {
		t.Errorf("the refresh is no request: %v", refresh)
	}
	items := map[string]string{}
	raw, _ := json.Marshal(completion["result"])
	var list struct {
		Items []struct {
			Label  string  `json:"label"`
			Kind   float64 `json:"kind"`
			Detail string  `json:"detail"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &list)
	for _, it := range list.Items {
		items[it.Label] = fmt.Sprintf("%v %s", it.Kind, it.Detail)
	}
	if items["thing.h"] != "17 header" || items["sub/"] != "19 folder" {
		t.Errorf("include names %v", items)
	}
	legend := result(t, init)["capabilities"].(map[string]any)["semanticTokensProvider"].(map[string]any)["legend"].(map[string]any)
	types := legend["tokenTypes"].([]any)
	data := result(t, tokens)["data"].([]any)
	line, char, found := 0, 0, false
	for i := 0; i+4 < len(data); i += 5 {
		dl, dc := int(data[i].(float64)), int(data[i+1].(float64))
		if dl > 0 {
			char = dc
		} else {
			char += dc
		}
		line += dl
		found = found || (line == 2 && char == 13 && types[int(data[i+3].(float64))] == "method")
	}
	if !found {
		t.Errorf("OnTick in void AShard::OnTick() is no method: %v", data)
	}
}

func TestClangd_AFilesParseShowsAsProgress(t *testing.T) {
	// Arrange
	e, root := session(t, "vs-solution", nil)
	e.start()
	main := filepath.Join(root, "Game", "src", "main.cpp")

	// Act
	e.openFile(main, "cpp")
	e.waitFor("textDocument/publishDiagnostics", main)
	_, before := e.await2(2, request(2, "textDocument/hover", main, 9, 3))

	// Assert: clangd may say the file is idle, which ends the parse, after
	// it has answered the hover.
	token := "bmeditor-clangd-parse " + uri(main)
	msgs := append(e.held, before...)
	var kinds []string
	deadline := time.After(60 * time.Second)
	for {
		kinds = kinds[:0]
		for _, p := range parseProgress(t, msgs) {
			if rest, ok := strings.CutPrefix(p, token+" "); ok {
				kinds = append(kinds, strings.Fields(rest)[0])
			}
		}
		if len(kinds) > 0 && kinds[len(kinds)-1] == "end" {
			break
		}
		select {
		case m, ok := <-e.msgs:
			if !ok {
				t.Fatalf("the relay closed waiting for the parse's end; log:\n%s", e.log.String())
			}
			msgs = append(msgs, m)
			continue
		case <-deadline:
		}
		break
	}
	if len(kinds) < 2 || kinds[0] != "begin" || kinds[len(kinds)-1] != "end" {
		t.Fatalf("the parse of main.cpp as progress: %v; log:\n%s", kinds, e.log.String())
	}
}

func TestClangd_TheProjectsNamesComeBeforeTheSystems(t *testing.T) {
	// Arrange
	e, root := session(t, "", map[string]string{
		"main.c": "#include <string.h>\n#include \"mine.h\"\nint main(void) {\n  me\n}\n",
		"mine.h": "void *mem_pool(int n);\nint mem_count(void);\n",
	})
	e.start()
	main := filepath.Join(root, "main.c")

	// Act
	e.openFile(main, "c")
	e.waitFor("textDocument/publishDiagnostics", main)
	completion, _ := e.await2(2, request(2, "textDocument/completion", main, 3, 4))

	// Assert: in the order the editor gives names that match as well.
	raw, _ := json.Marshal(completion["result"])
	var list struct {
		Items []struct {
			Label    string `json:"label"`
			SortText string `json:"sortText"`
		} `json:"items"`
	}
	_ = json.Unmarshal(raw, &list)
	slices.SortFunc(list.Items, func(a, b struct {
		Label    string `json:"label"`
		SortText string `json:"sortText"`
	}) int {
		return strings.Compare(a.SortText, b.SortText)
	})
	var order []string
	for _, it := range list.Items {
		order = append(order, it.Label)
	}
	at := func(name string) int { // a label may carry the signature
		return slices.IndexFunc(order, func(l string) bool { return l == name || strings.HasPrefix(l, name+"(") })
	}
	memcpy := at("memcpy")
	if memcpy < 0 {
		t.Skipf("no <string.h> here: %v", order)
	}
	if pool, count := at("mem_pool"), at("mem_count"); pool < 0 || count < 0 || pool > memcpy || count > memcpy {
		t.Fatalf("the project's names come first: %v", order)
	}
}
