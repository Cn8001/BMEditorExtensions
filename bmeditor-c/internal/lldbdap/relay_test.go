package lldbdap

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bmeditor-c/internal/frame"
	"bmeditor-c/internal/settings"
)

// peer is one side of the relay, as a test plays it.
type peer struct {
	t    *testing.T
	to   *frame.Writer
	msgs chan map[string]any
	seq  int
}

func (p *peer) read(r io.Reader) {
	in := bufio.NewReader(r)
	for {
		body, err := frame.Read(in)
		if err != nil {
			close(p.msgs)
			return
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		p.msgs <- m
	}
}

func (p *peer) next(what string, match func(map[string]any) bool) map[string]any {
	p.t.Helper()
	var seen []string
	timeout := time.After(20 * time.Second)
	for {
		select {
		case m, ok := <-p.msgs:
			if !ok {
				p.t.Fatalf("closed waiting for %s; got %v", what, seen)
			}
			if match(m) {
				return m
			}
			seen = append(seen, fmt.Sprintf("%.300v", m))
		case <-timeout:
			p.t.Fatalf("no %s; got %v", what, seen)
		}
	}
}

func (p *peer) event(name string) map[string]any {
	p.t.Helper()
	m := p.next(name, func(m map[string]any) bool { return m["event"] == name })
	body, _ := m["body"].(map[string]any)
	return body
}

func (p *peer) output(part string) {
	p.t.Helper()
	p.next("output "+part, func(m map[string]any) bool {
		b, _ := m["body"].(map[string]any)
		text, _ := b["output"].(string)
		return m["event"] == "output" && strings.Contains(text, part)
	})
}

func (p *peer) write(m map[string]any) {
	body, _ := json.Marshal(m)
	_ = p.to.Write(body)
}

func (p *peer) send(command string, args any) int {
	p.seq++
	p.write(map[string]any{"seq": p.seq, "type": "request", "command": command, "arguments": args})
	return p.seq
}

func (p *peer) answer(seq int) map[string]any {
	p.t.Helper()
	m := p.next("answer", func(m map[string]any) bool { return m["request_seq"] == float64(seq) })
	if m["success"] != true {
		p.t.Fatalf("failed: %v", m)
	}
	body, _ := m["body"].(map[string]any)
	return body
}

func (p *peer) call(command string, args any) map[string]any {
	p.t.Helper()
	return p.answer(p.send(command, args))
}

// request is the next request the adapter gets, answered with body.
func (p *peer) request(command string, body any) map[string]any {
	p.t.Helper()
	m := p.next(command, func(m map[string]any) bool { return m["type"] == "request" })
	if m["command"] != command {
		p.t.Fatalf("got %v, want %s", m, command)
	}
	p.write(map[string]any{"seq": 0, "type": "response", "request_seq": m["seq"], "command": command, "success": true, "body": body})
	args, _ := m["arguments"].(map[string]any)
	return args
}

// relayed is a relay between an editor and an adapter the test plays.
func relayed(t *testing.T, root string, s settings.Settings) (editor, adapter *peer) {
	t.Helper()
	editorIn, toRelay := io.Pipe()
	fromRelay, editorOut := io.Pipe()
	adapterIn, toAdapter := io.Pipe()
	fromAdapter, adapterOut := io.Pipe()
	r := newRelay(frame.NewWriter(editorOut), frame.NewWriter(toAdapter), func(string, ...string) (string, settings.Settings) { return root, s })
	go r.readEditor(bufio.NewReader(editorIn))
	go r.readAdapter(bufio.NewReader(fromAdapter))
	editor = &peer{t: t, to: frame.NewWriter(toRelay), msgs: make(chan map[string]any, 100)}
	adapter = &peer{t: t, to: frame.NewWriter(adapterOut), msgs: make(chan map[string]any, 100)}
	go editor.read(fromRelay)
	go adapter.read(adapterIn)
	t.Cleanup(func() {
		_ = toRelay.Close()
		_ = adapterOut.Close()
		_ = editorOut.Close()
		_ = toAdapter.Close()
	})
	return editor, adapter
}

func game(t *testing.T) string {
	return write(t, t.TempDir(), map[string]string{"Game.uproject": "", "Source/Game/Game.Build.cs": "", "Source/Game/Game.cpp": "", "Loose.cpp": ""})
}

func source(path string, breakpoints ...map[string]any) map[string]any {
	if breakpoints == nil {
		breakpoints = []map[string]any{}
	}
	return map[string]any{"source": map[string]any{"path": path}, "breakpoints": breakpoints}
}

func first(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	list, _ := body["breakpoints"].([]any)
	if len(list) == 0 {
		t.Fatalf("no breakpoints in %v", body)
	}
	return list[0].(map[string]any)
}

func initCommands(e, a *peer) []any {
	seq := e.send("launch", map[string]any{"program": "/x/UnrealEditor", WorkspaceArg: "/w", "initCommands": []string{"mine"}})
	args := a.request("launch", nil)
	e.answer(seq)
	if _, there := args[WorkspaceArg]; there {
		e.t.Errorf("lldb-dap got %v", args)
	}
	return args["initCommands"].([]any)
}

func TestRelay_SymbolsOnDemandAsSet(t *testing.T) {
	plain := t.TempDir()
	for _, c := range []struct {
		root, set string
		want      int
	}{{game(t), "auto", 3}, {plain, "auto", 1}, {plain, "ondemand", 3}, {game(t), "all", 1}} {
		s := settings.Defaults()
		s.LLDBSymbols = c.set
		e, a := relayed(t, c.root, s)
		got := initCommands(e, a)
		if len(got) != c.want || got[len(got)-1] != "mine" {
			t.Errorf("%s: init commands %v", c.set, got)
		}
	}
}

func TestRelay_ABreakpointIsSetInItsModuleAndKeptWhileWanted(t *testing.T) {
	// Arrange
	root := game(t)
	e, a := relayed(t, root, settings.Defaults())
	initCommands(e, a)
	path := filepath.Join(root, "Source", "Game", "Game.cpp")

	// Act: one, then another beside it, then only the other.
	seq := e.send("setBreakpoints", source(path, map[string]any{"line": 3, "condition": `s == "a\b"`}))
	set := a.request("evaluate", map[string]any{"result": "Breakpoint 7: no locations (pending).\nWARNING: Unable to resolve breakpoint to any actual locations.\n"})
	one := first(t, e.answer(seq))
	a.write(map[string]any{"type": "event", "event": "breakpoint", "body": map[string]any{"reason": "changed", "breakpoint": map[string]any{"id": 7, "line": 4, "verified": true}}})
	changed := e.event("breakpoint")["breakpoint"].(map[string]any)
	seq = e.send("setBreakpoints", source(path, map[string]any{"line": 3, "condition": `s == "a\b"`}, map[string]any{"line": 9}))
	second := a.request("evaluate", map[string]any{"result": "Breakpoint 8: where = Game.dll`f() + 4 at Game.cpp:10:2, address = 0x1\n"})
	both := e.answer(seq)["breakpoints"].([]any)
	seq = e.send("setBreakpoints", source(path, map[string]any{"line": 9}))
	deleted := a.request("evaluate", map[string]any{"result": "1 breakpoints deleted\n"})
	e.answer(seq)

	// Assert
	cmd := set["expression"].(string)
	for _, part := range []string{"`breakpoint set -N dap --file " + quote(path) + " --line 3", libraries("linux", "Game", "")[0][3:15], `--condition "s == \"a\\b\""`} {
		if !strings.Contains(cmd, part) {
			t.Errorf("%s has no %s", cmd, part)
		}
	}
	if one["verified"] != false || one["id"] != 7.0 || one["line"] != 3.0 {
		t.Errorf("pending %v", one)
	}
	if src, _ := changed["source"].(map[string]any); src["path"] != path || changed["line"] != 3.0 || changed["verified"] != true {
		t.Errorf("changed %v", changed)
	}
	if !strings.Contains(second["expression"].(string), "--line 9") || both[0].(map[string]any)["verified"] != true || both[1].(map[string]any)["line"] != 10.0 {
		t.Errorf("both %v after %v", both, second)
	}
	if deleted["expression"] != "`breakpoint delete 7" {
		t.Errorf("deleted with %v", deleted)
	}
}

func TestRelay_AnUnknownModuleIsSearchedForOrSkippedWithAWarning(t *testing.T) {
	root := game(t)
	path := filepath.Join(root, "Loose.cpp")

	// Search: lldb-dap gets the request as it is.
	e, a := relayed(t, root, settings.Defaults())
	initCommands(e, a)
	seq := e.send("setBreakpoints", source(path, map[string]any{"line": 1}))
	e.output("every module")
	a.request("setBreakpoints", map[string]any{"breakpoints": []any{map[string]any{"verified": true}}})
	if b := first(t, e.answer(seq)); b["verified"] != true {
		t.Errorf("searched %v", b)
	}

	// Skip: it is not set.
	s := settings.Defaults()
	s.LLDBUnknownModule = "skip"
	e, a = relayed(t, root, s)
	initCommands(e, a)
	seq = e.send("setBreakpoints", source(path, map[string]any{"line": 1}))
	e.output("not set")
	if b := first(t, e.answer(seq)); b["verified"] != false {
		t.Errorf("skipped %v", b)
	}
}

func TestRelay_PassesThroughWhenOffOrNotUnreal(t *testing.T) {
	off := settings.Defaults()
	off.LLDBModuleBreakpoints = false
	plain := write(t, t.TempDir(), map[string]string{"Game.Build.cs": "", "a.cpp": ""})
	for root, s := range map[string]settings.Settings{game(t): off, plain: settings.Defaults()} {
		e, a := relayed(t, root, s)
		initCommands(e, a)
		seq := e.send("setBreakpoints", source(filepath.Join(root, "a.cpp"), map[string]any{"line": 1}))
		a.request("setBreakpoints", map[string]any{"breakpoints": []any{}})
		e.answer(seq)
		seq = e.send("setFunctionBreakpoints", map[string]any{"breakpoints": []any{map[string]any{"name": "main"}}})
		a.request("setFunctionBreakpoints", map[string]any{"breakpoints": []any{}})
		e.answer(seq)
	}
}

func TestRelay_FunctionsInTheirModuleTheOthersByLLDBDAP(t *testing.T) {
	// Arrange
	e, a := relayed(t, game(t), settings.Defaults())
	initCommands(e, a)

	// Act
	seq := e.send("setFunctionBreakpoints", map[string]any{"breakpoints": []any{
		map[string]any{"name": "Tick"}, map[string]any{"name": "RenderCore!Flush"}, map[string]any{"name": "main"}}})
	flush := a.request("evaluate", map[string]any{"result": "Breakpoint 1: 2 locations.\n"})["expression"].(string)
	entry := a.request("evaluate", map[string]any{"result": "error: no such thing\n"})["expression"].(string)
	native := a.request("setFunctionBreakpoints", map[string]any{"breakpoints": []any{map[string]any{"verified": true, "id": 5}}})
	got := e.answer(seq)["breakpoints"].([]any)

	// Assert
	if !strings.Contains(flush, `--name "Flush"`) || !strings.Contains(flush, "UnrealEditor-RenderCore") {
		t.Errorf("Flush with %s", flush)
	}
	if !strings.Contains(entry, `--name "main" --shlib "UnrealEditor"`) {
		t.Errorf("main with %s", entry)
	}
	if first(t, native)["name"] != "Tick" {
		t.Errorf("lldb-dap got %v", native)
	}
	if got[0].(map[string]any)["id"] != 5.0 || got[1].(map[string]any)["verified"] != true || got[2].(map[string]any)["message"] != "no such thing" {
		t.Errorf("answers %v", got)
	}
}

func TestRelay_ALogpointLogsAndRunsOn(t *testing.T) {
	// Arrange
	root := game(t)
	e, a := relayed(t, root, settings.Defaults())
	initCommands(e, a)
	seq := e.send("setBreakpoints", source(filepath.Join(root, "Source", "Game", "Game.cpp"), map[string]any{"line": 3, "logMessage": "n is {n}"}))
	a.request("evaluate", map[string]any{"result": "Breakpoint 1: 2 locations.\n"})
	e.answer(seq)
	hit := map[string]any{"type": "event", "event": "stopped", "body": map[string]any{"reason": "breakpoint", "threadId": 4, "hitBreakpointIds": []int{1}}}
	stack := map[string]any{"stackFrames": []any{map[string]any{"id": 11}}}

	// Act
	a.write(hit)
	a.request("stackTrace", stack)
	eval := a.request("evaluate", map[string]any{"result": "42"})
	e.output("n is 42")
	a.request("continue", nil)

	// A pause meanwhile is not lost.
	a.write(hit)
	a.next("stackTrace", func(m map[string]any) bool { return m["command"] == "stackTrace" })
	pause := e.send("pause", map[string]any{"threadId": 4})
	a.request("pause", nil)
	e.answer(pause)
	a.write(map[string]any{"type": "response", "request_seq": firstSeq + 5, "command": "stackTrace", "success": true, "body": stack})
	a.request("evaluate", map[string]any{"result": "43"})
	stop := e.event("stopped")

	// Assert
	if eval["expression"] != "n" || eval["frameId"] != 11.0 {
		t.Errorf("evaluated %v", eval)
	}
	if stop["reason"] != "pause" || stop["threadId"] != 4.0 {
		t.Errorf("stopped %v", stop)
	}
}

func TestRelay_InitializedWaitsForTheLaunch(t *testing.T) {
	// Arrange
	e, a := relayed(t, t.TempDir(), settings.Defaults())

	// Act
	a.write(map[string]any{"type": "event", "event": "initialized"})
	a.write(map[string]any{"type": "event", "event": "output", "body": map[string]any{"output": "hello"}})
	got := e.next("a message", func(map[string]any) bool { return true })
	e.send("launch", map[string]any{"program": "/x/app"})

	// Assert
	if got["event"] != "output" {
		t.Fatalf("before the launch %v", got)
	}
	e.event("initialized")
}
