package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"bmeditor-c/internal/frame"
)

// The test binary is the fake clangd too: run with BMX_FAKE_CLANGD it
// serves a little of the protocol, enough to see what reaches it.
func TestMain(m *testing.M) {
	if os.Getenv("BMX_FAKE_CLANGD") == "1" {
		fakeClangd()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func fakeClangd() {
	in := bufio.NewReader(os.Stdin)
	out := frame.NewWriter(os.Stdout)
	texts := map[string]string{}
	versions := map[string]int{}
	answers := 0
	var lateHover []byte // a hover answered after the next signature help
	reply := func(id json.RawMessage, result any) {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
		_ = out.Write(body)
	}
	for {
		body, err := frame.Read(in)
		if err != nil {
			return
		}
		m := parse(body)
		var p struct {
			TextDocument struct {
				URI     string `json:"uri"`
				Text    string `json:"text"`
				Version int    `json:"version"`
			} `json:"textDocument"`
			ContentChanges []struct {
				Text string `json:"text"`
			} `json:"contentChanges"`
			Limit *int `json:"limit"`
		}
		_ = json.Unmarshal(m.Params, &p)
		switch m.Method {
		case "":
			answers++
		case "initialize":
			reply(m.ID, map[string]any{"capabilities": map[string]any{"hoverProvider": true}, "pid": os.Getpid(), "params": m.Params})
		case "textDocument/didOpen":
			texts[p.TextDocument.URI], versions[p.TextDocument.URI] = p.TextDocument.Text, p.TextDocument.Version
			_ = out.Write([]byte(`{"jsonrpc":"2.0","id":"s1","method":"window/workDoneProgress/create","params":{"token":"t"}}`))
			_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"window/logMessage","params":{"type":1,"message":"bad thing"}}`))
			_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"window/logMessage","params":{"type":3,"message":"info thing"}}`))
		case "textDocument/didChange":
			texts[p.TextDocument.URI], versions[p.TextDocument.URI] = p.ContentChanges[len(p.ContentChanges)-1].Text, p.TextDocument.Version
		case "test/hover":
			uri := p.TextDocument.URI
			reply(m.ID, map[string]any{"pid": os.Getpid(), "text": texts[uri], "version": versions[uri], "answers": answers, "open": len(texts)})
		case "textDocument/hover": // a macro's hover when the text has MACRO
			contents := "### function `inner`\n\n---\n```cpp\nvoid inner(int x)\n```"
			if strings.Contains(texts[p.TextDocument.URI], "MACRO") {
				contents = "### macro `MACRO`\n\n---\n```cpp\n#define MACRO(First, Second) inner(First)\n```"
			}
			body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"contents": map[string]any{"kind": "markdown", "value": contents}}})
			if strings.Contains(texts[p.TextDocument.URI], "LATE") {
				lateHover = body
				break
			}
			_ = out.Write(body)
		case "textDocument/signatureHelp": // clangd's: the call the macro's body makes
			reply(m.ID, map[string]any{"signatures": []any{map[string]any{"label": "inner(int x)", "parameters": []any{map[string]any{"label": []int{6, 11}}}}}, "activeSignature": 0, "activeParameter": 0})
			if lateHover != nil {
				_ = out.Write(lateHover)
				lateHover = nil
			}
		case "textDocument/completion":
			if p.Limit != nil { // the limit asked for, and more names than the editor gets
				items := []string{fmt.Sprintf(`{"label":"Draw_limit","kind":6,"detail":"%d","sortText":"0"}`, *p.Limit)}
				for i := range 150 {
					items = append(items, fmt.Sprintf(`{"label":"Draw%03d","kind":3,"detail":"void","sortText":"1%03d"}`, i, i))
				}
				_ = out.Write([]byte(`{"jsonrpc":"2.0","id":` + string(m.ID) + `,"result":{"isIncomplete":false,"items":[` + strings.Join(items, ",") + `]}}`))
				break
			}
			_ = out.Write([]byte(`{"jsonrpc":"2.0","id":` + string(m.ID) + `,"result":{"isIncomplete":false,"items":[` +
				`{"label":"Actor.h\"","kind":17,"insertText":"Actor.h\""},{"label":"Components/","kind":17,"insertText":"Components/"},` +
				`{"label":"vector>","kind":17},{"label":"x","kind":6,"detail":"int","insertText":"x"}]}}`))
		case "test/diagnose": // clangd has parsed the document, twice
			for range 2 {
				_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics","params":{"uri":"` + p.TextDocument.URI + `","diagnostics":[]}}`))
			}
			reply(m.ID, nil)
		case "test/parse": // clangd's status of the document as it parses it, and of another
			uri := p.TextDocument.URI
			for _, state := range []string{"parsing includes", "parsing includes, running Semantic Tokens", "running Hover", "idle"} {
				_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"textDocument/clangd.fileStatus","params":{"uri":"` + uri + `","state":"` + state + `"}}`))
			}
			_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"textDocument/clangd.fileStatus","params":{"uri":"file:///w/other.cpp","state":"parsing includes"}}`))
			reply(m.ID, nil)
		case "test/parsing": // a parse under way
			_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"textDocument/clangd.fileStatus","params":{"uri":"` + p.TextDocument.URI + `","state":"parsing main file"}}`))
			reply(m.ID, nil)
		case "test/index": // clangd's background index, up to its message
			for _, v := range []string{`{"kind":"begin","title":"indexing","percentage":0}`, `{"kind":"report","message":"0/1","percentage":0}`, `{"kind":"report","message":"0/1","percentage":0}`} {
				_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"$/progress","params":{"token":"backgroundIndexProgress","value":` + v + `}}`))
			}
			reply(m.ID, nil)
		case "test/indexed":
			for _, v := range []string{`{"kind":"report","message":"1/40","percentage":2.5}`, `{"kind":"report","message":"2/40","percentage":5}`, `{"kind":"end"}`} {
				_ = out.Write([]byte(`{"jsonrpc":"2.0","method":"$/progress","params":{"token":"backgroundIndexProgress","value":` + v + `}}`))
			}
			reply(m.ID, nil)
		case "test/slow":
		case "test/crash":
			os.Exit(3)
		case "shutdown":
			reply(m.ID, nil)
		case "exit":
			os.Exit(0)
		}
	}
}

func fake() (*exec.Cmd, error) {
	cmd := exec.Command(os.Args[0])
	// Under -race a process sleeps a second as it exits; serve waits for
	// clangd to end.
	cmd.Env = append(os.Environ(), "BMX_FAKE_CLANGD=1", "GORACE=atexit_sleep_ms=0")
	return cmd, nil
}

// editor is the editor's side of serve.
type editor struct {
	t      *testing.T
	to     *frame.Writer
	input  io.Closer
	msgs   chan map[string]any
	served chan error
	ended  chan struct{} // closed once serve has returned
	log    *syncBuffer
	held   []map[string]any // notifications waitFor passed over
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

const initialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"rootUri":"file:///w","capabilities":{"textDocument":{"hover":{}}}}}`

func open(t *testing.T, inactive bool) *editor {
	t.Helper()
	return openWith(t, options{launch: fake, inactive: inactive}, initialize)
}

// openWith runs serve with o, the editor's first message being first; o's
// log is the editor's.
func openWith(t *testing.T, o options, first string) *editor {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	e := &editor{t: t, to: frame.NewWriter(inW), input: inW, msgs: make(chan map[string]any, 100), served: make(chan error, 1), ended: make(chan struct{}), log: &syncBuffer{}}
	go func() {
		o.log = e.log
		e.served <- serve(bufio.NewReader(inR), frame.NewWriter(outW), []byte(first), o)
		close(e.ended)
		_ = outW.Close()
	}()
	go func() {
		br := bufio.NewReader(outR)
		for {
			body, err := frame.Read(br)
			if err != nil {
				close(e.msgs)
				return
			}
			var m map[string]any
			_ = json.Unmarshal(body, &m)
			e.msgs <- m
		}
	}()
	t.Cleanup(func() {
		_ = inW.Close()
		select {
		case <-e.ended: // and clangd with it, before its folder goes
		case <-time.After(10 * time.Second):
			t.Error("the relay did not end after the editor's input did")
		}
	})
	return e
}

func (e *editor) send(v string) {
	e.t.Helper()
	if err := e.to.Write([]byte(v)); err != nil {
		e.t.Fatal(err)
	}
}

// await reads messages up to the answer to id, and gives it with the
// messages before it.
func (e *editor) await(id any) (map[string]any, []map[string]any) {
	e.t.Helper()
	want := fmt.Sprint(id)
	var before []map[string]any
	for {
		select {
		case m, ok := <-e.msgs:
			if !ok {
				e.t.Fatalf("the relay closed before answering %v; got %v", id, before)
			}
			if _, isReq := m["method"]; !isReq && fmt.Sprint(m["id"]) == want {
				return m, before
			}
			before = append(before, m)
		case <-time.After(10 * time.Second):
			e.t.Fatalf("no answer to %v; got %v", id, before)
		}
	}
}

func (e *editor) start() map[string]any {
	e.t.Helper()
	init, _ := e.await(1)
	e.send(`{"jsonrpc":"2.0","method":"initialized","params":{}}`)
	return init
}

func result(t *testing.T, m map[string]any) map[string]any {
	t.Helper()
	r, ok := m["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %v", m)
	}
	return r
}

func hover(id int, uri string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"test/hover","params":{"textDocument":{"uri":%q}}}`, id, uri)
}

func didOpen(uri, lang, text string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","method":"textDocument/didOpen","params":{"textDocument":{"uri":%q,"languageId":%q,"version":1,"text":%q}}}`, uri, lang, text)
}

func TestServe_AsksForInactiveRegionsAndKeepsTheEditorsCapabilities(t *testing.T) {
	// Arrange
	e := open(t, true)

	// Act
	init := e.start()

	// Assert
	params := result(t, init)["params"].(map[string]any)
	td := params["capabilities"].(map[string]any)["textDocument"].(map[string]any)
	if td["hover"] == nil || td["inactiveRegionsCapabilities"].(map[string]any)["inactiveRegions"] != true {
		t.Fatalf("textDocument capabilities %v", td)
	}
}

func TestServe_CAndCppReachOneClangd(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()

	// Act
	e.send(didOpen("file:///w/a.c", "c", "int a;"))
	e.send(didOpen("file:///w/b.cpp", "cpp", "int b;"))
	c, _ := e.await2(2, hover(2, "file:///w/a.c"))
	cpp, _ := e.await2(3, hover(3, "file:///w/b.cpp"))

	// Assert
	rc, rcpp := result(t, c), result(t, cpp)
	if rc["pid"] != rcpp["pid"] || rc["text"] != "int a;" || rcpp["text"] != "int b;" || rcpp["open"] != float64(2) {
		t.Fatalf("c %v, cpp %v", rc, rcpp)
	}
}

func (e *editor) await2(id int, request string) (map[string]any, []map[string]any) {
	e.t.Helper()
	e.send(request)
	return e.await(id)
}

func TestServe_ClangdsRequestsAndLogs(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()

	// Act
	e.send(didOpen("file:///w/a.c", "c", "x"))
	_, before := e.await2(2, hover(2, "file:///w/a.c"))
	e.send(`{"jsonrpc":"2.0","id":"s1","result":null}`)
	after, _ := e.await2(3, hover(3, "file:///w/a.c"))

	// Assert
	var methods []string
	for _, m := range before {
		methods = append(methods, fmt.Sprint(m["method"]))
	}
	if strings.Join(methods, " ") != "window/workDoneProgress/create window/logMessage window/logMessage" {
		t.Fatalf("clangd's messages %q", methods)
	}
	if result(t, after)["answers"] != float64(1) {
		t.Fatalf("the editor's answer did not reach clangd: %v", after)
	}
	if log := e.log.String(); !strings.Contains(log, "clangd: bad thing") || strings.Contains(log, "info thing") {
		t.Fatalf("log %q", log)
	}
}

func TestServe_RestartFailsWhatWasPendingAndReopensTheDocuments(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))
	first, before := e.await2(2, hover(2, "file:///w/a.cpp"))
	pid := result(t, first)["pid"]
	_ = before
	e.send(`{"jsonrpc":"2.0","id":3,"method":"test/slow","params":{}}`)

	// Act
	e.send(`{"jsonrpc":"2.0","id":4,"method":"bmeditor/restart","params":{}}`)
	slow, _ := e.await(3)
	restarted, _ := e.await(4)
	e.send(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///w/a.cpp","version":2},"contentChanges":[{"text":"int changed;"}]}}`)
	e.send(`{"jsonrpc":"2.0","id":"s1","result":null}`) // an answer to the old clangd
	after, _ := e.await2(5, hover(5, "file:///w/a.cpp"))

	// Assert
	if code := slow["error"].(map[string]any)["code"]; code != float64(contentModified) {
		t.Fatalf("the pending request got %v", slow)
	}
	if _, ok := restarted["result"]; !ok {
		t.Fatalf("restart answered %v", restarted)
	}
	r := result(t, after)
	if r["pid"] == pid || r["text"] != "int changed;" || r["version"] != float64(2) || r["answers"] != float64(0) {
		t.Fatalf("after the restart %v (old pid %v)", r, pid)
	}
}

func TestServe_ChangesDuringARestartAreNotSentTwice(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "ab"))

	// Act: the change is sent at once after the restart, before the new
	// clangd has answered its initialize.
	e.send(`{"jsonrpc":"2.0","id":4,"method":"bmeditor/restart","params":{}}`)
	e.send(`{"jsonrpc":"2.0","method":"textDocument/didChange","params":{"textDocument":{"uri":"file:///w/a.cpp","version":2},"contentChanges":[{"range":{"start":{"line":0,"character":1},"end":{"line":0,"character":1}},"text":"X"}]}}`)
	e.await(4)
	after, _ := e.await2(5, hover(5, "file:///w/a.cpp"))

	// Assert
	if r := result(t, after); r["text"] != "aXb" || r["version"] != float64(2) {
		t.Fatalf("after the restart %v", r)
	}
}

func TestServe_StartsClangdAgainAfterACrash(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()
	e.send(didOpen("file:///w/a.c", "c", "int a;"))
	first, _ := e.await2(2, hover(2, "file:///w/a.c"))
	e.send(`{"jsonrpc":"2.0","id":3,"method":"test/slow","params":{}}`)

	// Act
	e.send(`{"jsonrpc":"2.0","method":"test/crash","params":{}}`)
	slow, _ := e.await(3)
	var after map[string]any
	for i := 10; i < 60; i++ { // until the new clangd answers
		m, _ := e.await2(i, hover(i, "file:///w/a.c"))
		if _, ok := m["result"]; ok {
			after = m
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Assert
	if slow["error"] == nil {
		t.Fatalf("the pending request got %v", slow)
	}
	if after == nil || result(t, after)["pid"] == result(t, first)["pid"] || result(t, after)["text"] != "int a;" {
		t.Fatalf("after the crash %v", after)
	}
	if !strings.Contains(e.log.String(), "it stopped (exit status 3); starting it again") {
		t.Fatalf("log %q", e.log.String())
	}
}

func TestServe_GivesUpOnAClangdThatKeepsCrashing(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()

	// Act
	var gaveUp map[string]any
	for i := 0; i < crashLimit+1 && gaveUp == nil; i++ {
		e.send(`{"jsonrpc":"2.0","method":"test/crash","params":{}}`)
		for id := 100 * (i + 1); ; id++ {
			m, before := e.await2(id, hover(id, "file:///w/a.c"))
			for _, b := range before {
				if b["method"] == "window/showMessage" {
					gaveUp = b
				}
			}
			if _, ok := m["result"]; ok || gaveUp != nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	refused, _ := e.await2(999, hover(999, "file:///w/a.c"))

	// Assert
	if gaveUp == nil {
		t.Fatal("the editor was not told")
	}
	if refused["error"] == nil {
		t.Fatalf("a request after giving up got %v", refused)
	}
}

func TestServe_ExitEndsClangdAndServe(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()

	// Act
	e.await2(2, `{"jsonrpc":"2.0","id":2,"method":"shutdown"}`)
	e.send(`{"jsonrpc":"2.0","method":"exit"}`)

	// Assert
	select {
	case err := <-e.served:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return after exit")
	}
}

func TestServe_TheEditorLeaving(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()

	// Act
	_ = e.input.Close()

	// Assert
	select {
	case <-e.served:
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return when the editor left")
	}
}

func TestServe_RefusesWhenClangdCannotStart(t *testing.T) {
	// Arrange
	var out bytes.Buffer
	broken := func() (*exec.Cmd, error) { return exec.Command("/no/such/clangd"), nil }

	// Act
	err := serve(bufio.NewReader(strings.NewReader("")), frame.NewWriter(&out), []byte(initialize), options{launch: broken, log: io.Discard})

	// Assert
	body, rerr := frame.Read(bufio.NewReader(&out))
	if err == nil || rerr != nil || !strings.Contains(string(body), "-32002") {
		t.Fatalf("err %v, answer %s", err, body)
	}
}

func TestServe_AnswersBeforeTheDatabaseIsWrittenThenReadsIt(t *testing.T) {
	// Arrange: writing the database takes longer than the editor waits.
	written := make(chan struct{})
	o := options{launch: fake, prepare: func() bool {
		<-written
		return true
	}}
	e := openWith(t, o, initialize)

	// Act
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))
	before, _ := e.await2(2, hover(2, "file:///w/a.cpp"))
	close(written)
	var after map[string]any
	for id := 3; ; id++ {
		m, _ := e.await2(id, hover(id, "file:///w/a.cpp"))
		if r, ok := m["result"].(map[string]any); ok && r["pid"] != result(t, before)["pid"] {
			after = r
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Assert: clangd started again, with the document.
	if after["text"] != "int a;" || after["open"] != float64(1) {
		t.Fatalf("after the database %v", after)
	}
	if !strings.Contains(e.log.String(), "compilation database is written") {
		t.Errorf("log %q", e.log.String())
	}
}

func TestServe_NoDatabaseWrittenNoRestart(t *testing.T) {
	o := options{launch: fake, prepare: func() bool { return false }}
	e := openWith(t, o, initialize)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))
	first, _ := e.await2(2, hover(2, "file:///w/a.cpp"))
	time.Sleep(50 * time.Millisecond)
	second, _ := e.await2(3, hover(3, "file:///w/a.cpp"))
	if result(t, first)["pid"] != result(t, second)["pid"] {
		t.Fatal("clangd started again without a new database")
	}
}

func TestServe_ADatabaseWrittenAtOnceLeavesInitializeAnswered(t *testing.T) {
	// Arrange: a small folder's database is written before clangd answers
	// the editor's initialize.
	o := options{launch: fake, prepare: func() bool { return true }}
	e := openWith(t, o, initialize)

	// Act
	init := e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))
	var after map[string]any
	for id := 2; ; id++ {
		m, _ := e.await2(id, hover(id, "file:///w/a.cpp"))
		if strings.Contains(e.log.String(), "compilation database is written") {
			if r, ok := m["result"].(map[string]any); ok && r["open"] == float64(1) {
				after = r
				break
			}
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Assert: the editor's initialize got clangd's answer, not an error,
	// and the restarted clangd has the document.
	if init["error"] != nil || init["result"] == nil {
		t.Fatalf("initialize was answered %v", init)
	}
	if after["text"] != "int a;" {
		t.Fatalf("after the database %v", after)
	}
}

func TestServe_IncludeNamesReadAsVisualStudios(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "#include \""))

	// Act
	got, _ := e.await2(2, `{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///w/a.cpp"},"position":{"line":0,"character":10}}}`)

	// Assert
	var shown []string
	for _, it := range result(t, got)["items"].([]any) {
		i := it.(map[string]any)
		shown = append(shown, fmt.Sprintf("%v|%v|%v|%v", i["label"], i["kind"], i["detail"], i["insertText"]))
	}
	want := `Actor.h|17|header|Actor.h" Components/|19|folder|Components/ vector|17|header|vector> x|6|int|x`
	if strings.Join(shown, " ") != want {
		t.Fatalf("items\n%s\nwant\n%s", strings.Join(shown, " "), want)
	}
}

func TestServe_AClosedQuoteIsNotInsertedAgain(t *testing.T) {
	// Arrange: the editor closed the quote as it was typed.
	e := open(t, false)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", `#include "A"`))

	// Act
	got, _ := e.await2(2, `{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///w/a.cpp"},"position":{"line":0,"character":11}}}`)

	// Assert: Actor.h, not Actor.h", and a folder as clangd sent it.
	var shown []string
	for _, it := range result(t, got)["items"].([]any) {
		i := it.(map[string]any)
		shown = append(shown, fmt.Sprintf("%v|%v", i["label"], i["insertText"]))
	}
	if want := `Actor.h|Actor.h Components/|Components/ vector|vector> x|x`; strings.Join(shown, " ") != want {
		t.Fatalf("items\n%s\nwant\n%s", strings.Join(shown, " "), want)
	}
}

func TestServe_AMacrosSignatureIsItsOwn(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"a macro", "MACRO(a, ", "MACRO(First, Second) 1"},
		{"a macro whose hover comes last", "MACRO(a, /*LATE*/", "MACRO(First, Second) 1"},
		{"a function", "func(a, ", "inner(int x) 0"},
		{"no call", "x = 1", "inner(int x) 0"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Arrange
			e := open(t, false)
			e.start()
			e.send(didOpen("file:///w/a.cpp", "cpp", c.text))

			// Act
			got, _ := e.await2(2, fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"textDocument/signatureHelp","params":{"textDocument":{"uri":"file:///w/a.cpp"},"position":{"line":0,"character":%d}}}`, len(c.text)))

			// Assert
			sig := result(t, got)["signatures"].([]any)[0].(map[string]any)
			if s := fmt.Sprintf("%v %v", sig["label"], result(t, got)["activeParameter"]); s != c.want {
				t.Fatalf("%s, want %s", s, c.want)
			}
		})
	}
}

func TestServe_CompletionAsksClangdForMoreAndKeepsTheBest(t *testing.T) {
	for _, c := range []struct {
		name string
		o    options
		want string
	}{
		{"its own limit", options{launch: fake}, "limit 500, 100 items"},
		{"the user's --limit-results", options{launch: fake, userLimit: true}, "no limit, 4 items"},
	} {
		t.Run(c.name, func(t *testing.T) {
			// Arrange
			e := openWith(t, c.o, initialize)
			e.start()
			e.send(didOpen("file:///w/a.cpp", "cpp", "  Dra"))

			// Act
			got, _ := e.await2(2, `{"jsonrpc":"2.0","id":2,"method":"textDocument/completion","params":{"textDocument":{"uri":"file:///w/a.cpp"},"position":{"line":0,"character":5}}}`)

			// Assert
			list := result(t, got)
			items := list["items"].([]any)
			limit := "no limit"
			for _, it := range items {
				if i := it.(map[string]any); i["label"] == "Draw_limit" {
					limit = "limit " + fmt.Sprint(i["detail"])
				}
			}
			if s := fmt.Sprintf("%s, %d items", limit, len(items)); s != c.want || list["isIncomplete"] != true {
				t.Fatalf("%s, incomplete %v; want %s", s, list["isIncomplete"], c.want)
			}
		})
	}
}

const initializeRefreshing = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"rootUri":"file:///w","capabilities":{"workspace":{"semanticTokens":{"refreshSupport":true}}}}}`

func diagnose(id int, uri string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"test/diagnose","params":{"textDocument":{"uri":%q}}}`, id, uri)
}

// refreshesIn are the semantic token refreshes among msgs.
func refreshesIn(msgs []map[string]any) []string {
	var ids []string
	for _, m := range msgs {
		if m["method"] == "workspace/semanticTokens/refresh" {
			ids = append(ids, fmt.Sprint(m["id"]))
		}
	}
	return ids
}

func TestServe_AsksForSemanticTokensAgainOnceADocumentIsParsed(t *testing.T) {
	// Arrange
	e := openWith(t, options{launch: fake}, initializeRefreshing)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))

	// Act
	_, parsed := e.await2(2, diagnose(2, "file:///w/a.cpp"))
	e.send(`{"jsonrpc":"2.0","id":"bmeditor-tokens-1","result":null}`) // the editor's answer
	_, again := e.await2(3, diagnose(3, "file:///w/a.cpp"))
	e.await2(4, `{"jsonrpc":"2.0","id":4,"method":"bmeditor/restart","params":{}}`)
	_, restarted := e.await2(5, diagnose(5, "file:///w/a.cpp"))
	_, unopened := e.await2(6, diagnose(6, "file:///w/b.cpp"))
	answers, _ := e.await2(7, hover(7, "file:///w/a.cpp"))

	// Assert
	if got := refreshesIn(parsed); len(got) != 1 || got[0] != "bmeditor-tokens-1" {
		t.Fatalf("after the first diagnostics: %v", got)
	}
	if got := refreshesIn(again); len(got) != 0 {
		t.Fatalf("the document was parsed already: %v", got)
	}
	if got := refreshesIn(restarted); len(got) != 1 {
		t.Fatalf("a new clangd parses it again: %v", got)
	}
	if got := refreshesIn(unopened); len(got) != 0 {
		t.Fatalf("a document the editor has not open: %v", got)
	}
	if result(t, answers)["answers"] != float64(0) {
		t.Fatalf("the editor's answer to a refresh reached clangd: %v", answers)
	}
}

func TestServe_NoRefreshForAnEditorThatCannot(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))

	// Act
	_, parsed := e.await2(2, diagnose(2, "file:///w/a.cpp"))

	// Assert
	if got := refreshesIn(parsed); len(got) != 0 {
		t.Fatalf("refreshes %v", got)
	}
}

func fileTest(id int, method, uri string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":{"textDocument":{"uri":%q}}}`, id, method, uri)
}

// parseProgress are the kinds (and the title of a begin) of the parse
// progress among msgs; a clangd.fileStatus passed on fails the test.
func parseProgress(t *testing.T, msgs []map[string]any) []string {
	t.Helper()
	var out []string
	for _, m := range msgs {
		if m["method"] == "textDocument/clangd.fileStatus" {
			t.Fatalf("clangd's file status reached the editor: %v", m)
		}
		if m["method"] != "$/progress" {
			continue
		}
		p := m["params"].(map[string]any)
		v := p["value"].(map[string]any)
		s := fmt.Sprint(p["token"], " ", v["kind"])
		if title, ok := v["title"]; ok {
			s += " " + fmt.Sprint(title)
		}
		out = append(out, s)
	}
	return out
}

func TestServe_ShowsAnOpenDocumentsParseAsProgress(t *testing.T) {
	// Arrange
	e := open(t, false)
	init := e.start()
	e.send(didOpen("file:///w/My%20Game.cpp", "cpp", "int a;"))

	// Act
	_, parse := e.await2(2, fileTest(2, "test/parse", "file:///w/My%20Game.cpp"))
	_, parsing := e.await2(3, fileTest(3, "test/parsing", "file:///w/My%20Game.cpp"))
	e.send(`{"jsonrpc":"2.0","method":"textDocument/didClose","params":{"textDocument":{"uri":"file:///w/My%20Game.cpp"}}}`)
	_, closed := e.await2(4, hover(4, "file:///w/My%20Game.cpp"))

	// Assert
	opts, _ := result(t, init)["params"].(map[string]any)["initializationOptions"].(map[string]any)
	if opts["clangdFileStatus"] != true {
		t.Fatalf("initializationOptions %v", opts)
	}
	token := "bmeditor-clangd-parse file:///w/My%20Game.cpp"
	if got, want := parseProgress(t, parse), []string{token + " begin My Game.cpp", token + " report", token + " end"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a parse to its end: %v, want %v", got, want)
	}
	if got, want := parseProgress(t, parsing), []string{token + " begin My Game.cpp"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a parse under way: %v, want %v", got, want)
	}
	if got, want := parseProgress(t, closed), []string{token + " end"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("closing the document: %v, want %v", got, want)
	}
}

func TestServe_AShortParseDoesNotShow(t *testing.T) {
	// Arrange: clangd parses the file again after every key.
	e := openWith(t, options{launch: fake, parseAfter: 100 * time.Millisecond}, initialize)
	e.start()
	e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))
	token := "bmeditor-clangd-parse file:///w/a.cpp"

	// Act
	_, quick := e.await2(2, fileTest(2, "test/parse", "file:///w/a.cpp"))
	time.Sleep(300 * time.Millisecond)
	_, afterQuick := e.await2(3, hover(3, "file:///w/a.cpp"))
	_, slow := e.await2(4, fileTest(4, "test/parsing", "file:///w/a.cpp"))
	time.Sleep(300 * time.Millisecond)
	_, afterSlow := e.await2(5, hover(5, "file:///w/a.cpp"))

	// Assert
	if got := parseProgress(t, append(quick, afterQuick...)); len(got) != 0 {
		t.Fatalf("a parse that ended at once showed: %v", got)
	}
	if got := parseProgress(t, slow); len(got) != 0 {
		t.Fatalf("a parse showed before parseAfter: %v", got)
	}
	if got, want := parseProgress(t, afterSlow), []string{token + " begin a.cpp"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("a parse still running after parseAfter: %v, want %v", got, want)
	}
}

// indexProgress are the values of the index's progress among msgs.
func indexProgress(msgs []map[string]any) []string {
	var out []string
	for _, m := range msgs {
		if p, _ := m["params"].(map[string]any); m["method"] == "$/progress" && p["token"] == indexToken {
			v := p["value"].(map[string]any)
			out = append(out, strings.TrimSpace(fmt.Sprint(v["kind"], " ", v["title"], " ", v["message"])))
		}
	}
	return out
}

func TestServe_LoadingTheIndexIsNotShownAsIndexing(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()

	// Act
	_, loading := e.await2(2, fileTest(2, "test/index", ""))
	_, counting := e.await2(3, fileTest(3, "test/indexed", ""))

	// Assert
	if got, want := indexProgress(loading), []string{"begin Loading index… <nil>"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("while it loads %q, want %q", got, want)
	}
	want := []string{"end <nil> <nil>", "begin indexing <nil>", "report <nil> 1/40", "report <nil> 2/40", "end <nil> <nil>"}
	if got := indexProgress(counting); !reflect.DeepEqual(got, want) {
		t.Fatalf("while it indexes %q, want %q", got, want)
	}
}

func TestServe_ARestartEndsTheIndexsProgress(t *testing.T) {
	// Arrange
	e := open(t, false)
	e.start()
	e.await2(2, fileTest(2, "test/index", ""))

	// Act
	_, got := e.await2(3, `{"jsonrpc":"2.0","id":3,"method":"bmeditor/restart"}`)

	// Assert
	if got := indexProgress(got); !reflect.DeepEqual(got, []string{"end <nil> <nil>"}) {
		t.Fatalf("progress %q", got)
	}
}

func TestServe_ShowsTheWorkTheSettingPicks(t *testing.T) {
	for _, c := range []struct {
		status      string
		index, file bool
	}{{"all", true, true}, {"index", true, false}, {"file", false, true}, {"none", false, false}} {
		t.Run(c.status, func(t *testing.T) {
			// Arrange
			e := openWith(t, options{launch: fake, status: func() string { return c.status }}, initialize)
			e.start()
			e.send(didOpen("file:///w/a.cpp", "cpp", "int a;"))

			// Act
			_, index := e.await2(2, fileTest(2, "test/index", ""))
			_, indexed := e.await2(3, fileTest(3, "test/indexed", ""))
			_, file := e.await2(4, fileTest(4, "test/parse", "file:///w/a.cpp"))

			// Assert
			if got := len(indexProgress(append(index, indexed...))) > 0; got != c.index {
				t.Errorf("the index shows: %v", got)
			}
			if got := len(parseProgress(t, file)) > 0; got != c.file {
				t.Errorf("the file's parse shows: %v", got)
			}
		})
	}
}
