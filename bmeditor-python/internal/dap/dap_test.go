package dap

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bmeditor-python/internal/frame"
	"bmeditor-python/internal/runconf"
	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/testkit"
	"bmeditor-python/internal/tools"
)

type client struct {
	t      *testing.T
	w      *frame.Writer
	in     io.Closer
	msgs   chan message
	seq    int
	output string
	done   chan error
}

func connect(t *testing.T) (*client, tools.Tools) {
	kit := testkit.Tools(t)
	er, rw := io.Pipe()
	rr, ew := io.Pipe()
	c := &client{t: t, w: frame.NewWriter(ew), in: ew, msgs: make(chan message, 1000), done: make(chan error, 1)}
	go func() {
		c.done <- serve(rr, rw, t.TempDir(), func(settings.Settings) tools.Tools { return kit })
	}()
	go func() {
		br := bufio.NewReader(er)
		for {
			b, err := frame.Read(br)
			if err != nil {
				return
			}
			var m message
			_ = json.Unmarshal(b, &m)
			c.msgs <- m
		}
	}()
	t.Cleanup(func() { ew.Close() })
	return c, kit
}

func (c *client) send(command string, args any) int {
	c.seq++
	a, _ := json.Marshal(args)
	b, _ := json.Marshal(message{Seq: c.seq, Type: "request", Command: command, Arguments: a})
	_ = c.w.Write(b)
	return c.seq
}

func (c *client) until(what string, ok func(message) bool) message {
	c.t.Helper()
	end := time.After(25 * time.Second)
	for {
		select {
		case m := <-c.msgs:
			if m.Event == "output" {
				var o struct{ Output string }
				_ = json.Unmarshal(m.Body, &o)
				c.output += o.Output
			}
			if ok(m) {
				return m
			}
			if m.Type == "response" && !m.Success {
				c.t.Fatalf("waiting for %s: %s failed: %s", what, m.Command, m.Message)
			}
		case <-end:
			c.t.Fatalf("no %s; output so far: %q", what, c.output)
		}
	}
}

func (c *client) ask(command string, args any, into any) {
	c.t.Helper()
	seq := c.send(command, args)
	m := c.until("answer to "+command, func(m message) bool { return m.Type == "response" && m.RequestSeq == seq })
	if !m.Success {
		c.t.Fatalf("%s: %s", command, m.Message)
	}
	if into != nil {
		if err := json.Unmarshal(m.Body, into); err != nil {
			c.t.Fatal(err)
		}
	}
}

func (c *client) event(name string) message {
	c.t.Helper()
	return c.until(name, func(m message) bool { return m.Event == name })
}

// launch goes as the editor does it: launch, breakpoints once initialized.
func (c *client) launch(request string, args map[string]any, file string, lines ...int) {
	c.t.Helper()
	c.ask("initialize", map[string]any{"adapterID": "python/debugpy", "linesStartAt1": true, "columnsStartAt1": true, "pathFormat": "path"}, nil)
	c.send(request, args)
	c.event("initialized")
	var bps []map[string]int
	for _, l := range lines {
		bps = append(bps, map[string]int{"line": l})
	}
	c.ask("setBreakpoints", map[string]any{"source": map[string]string{"path": file}, "breakpoints": bps}, nil)
	c.ask("setExceptionBreakpoints", map[string]any{"filters": []string{"uncaught"}}, nil)
	c.send("configurationDone", nil)
}

func (c *client) locals(m message) (thread int, locals map[string]string, line int) {
	c.t.Helper()
	var s struct{ ThreadID int }
	_ = json.Unmarshal(m.Body, &s)
	var st struct{ StackFrames []struct{ ID, Line int } }
	c.ask("stackTrace", map[string]int{"threadId": s.ThreadID}, &st)
	var sc struct {
		Scopes []struct{ VariablesReference int }
	}
	c.ask("scopes", map[string]int{"frameId": st.StackFrames[0].ID}, &sc)
	var vs struct {
		Variables []struct{ Name, Value string }
	}
	c.ask("variables", map[string]int{"variablesReference": sc.Scopes[0].VariablesReference}, &vs)
	locals = map[string]string{}
	for _, v := range vs.Variables {
		locals[v.Name] = v.Value
	}
	return s.ThreadID, locals, st.StackFrames[0].Line
}

func TestBreakpointInputAndException(t *testing.T) {
	t.Parallel()
	c, _ := connect(t)
	root := t.TempDir()
	i := testkit.Venv(t, root)
	file := filepath.Join(root, "a.py")
	testkit.Write(t, root, map[string]string{"a.py": "name = input('name? ')\nn = len(name)\nprint('hi', name, 'é')\nraise ValueError('no')\n"})
	in := filepath.Join(root, "in")
	testkit.Write(t, root, map[string]string{"in": "Ada\n"})
	c.launch("launch", map[string]any{"program": file, "python": []string{i.Path}, "cwd": root, StdinArg: in}, file, 3)
	thread, locals, line := c.locals(c.event("stopped"))
	if line != 3 || locals["name"] != "'Ada'" || locals["n"] != "3" {
		t.Errorf("stopped at %d with %v", line, locals)
	}
	c.send("continue", map[string]int{"threadId": thread})
	m := c.event("stopped")
	if !strings.Contains(string(m.Body), "exception") {
		t.Errorf("stopped for %s", m.Body)
	}
	c.send("continue", map[string]int{"threadId": thread})
	c.event("terminated")
	for _, want := range []string{"name? ", "hi Ada é\n", "ValueError: no"} {
		if !strings.Contains(c.output, want) {
			t.Errorf("no %q in the output %q", want, c.output)
		}
	}
	c.send("disconnect", map[string]any{})
	select {
	case <-c.done:
	case <-time.After(10 * time.Second):
		t.Error("the adapter did not end")
	}
}

// F5 on a file outside a Python project: the editor's own launch.
func TestEditorsOwnLaunchStopsOnEntry(t *testing.T) {
	t.Parallel()
	c, _ := connect(t)
	root := t.TempDir()
	testkit.Venv(t, root)
	file := filepath.Join(root, "b.py")
	testkit.Write(t, root, map[string]string{"b.py": "import sys\nx = sys.argv[1:]\nprint(x)\n"})
	c.launch("launch", map[string]any{"program": file, "cwd": root, "args": `one "two three"`, "stopOnEntry": true}, file)
	thread, _, line := c.locals(c.event("stopped"))
	if line != 1 {
		t.Errorf("stopped at line %d", line)
	}
	c.send("continue", map[string]int{"threadId": thread})
	c.event("terminated")
	if !strings.Contains(c.output, "['one', 'two three']") {
		t.Errorf("output %q", c.output)
	}
}

func TestAttachByPort(t *testing.T) {
	t.Parallel()
	c, kit := connect(t)
	root := t.TempDir()
	i := testkit.Venv(t, root)
	dir, err := kit.Debugpy(testkit.Context(t), i.Minor, testkit.Quiet)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "loop.py")
	testkit.Write(t, root, map[string]string{"loop.py": "import time\nn = 0\nwhile True:\n    n += 1\n    time.sleep(0.05)\n"})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	cmd := exec.Command(i.Path, "-m", "debugpy", "--listen", fmt.Sprintf("127.0.0.1:%d", port), file)
	cmd.Env = append(os.Environ(), "PYTHONPATH="+dir)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	for n := 0; n < 200; n++ {
		// Taken means debugpy listens; connecting to see would be its client.
		s, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			break
		}
		s.Close()
		time.Sleep(50 * time.Millisecond)
	}
	c.launch("attach", map[string]any{"connect": map[string]any{"host": "127.0.0.1", "port": port}, "cwd": root}, file, 4)
	if _, locals, line := c.locals(c.event("stopped")); line != 4 || locals["n"] == "" {
		t.Errorf("stopped at %d with %v", line, locals)
	}
}

// The launches the backend makes of its configurations: a FastAPI app under
// uvicorn, and an entry point of pyproject.toml.
func TestConfigurationsAreDebugged(t *testing.T) {
	t.Parallel()
	testkit.Tools(t)
	root := t.TempDir()
	i := testkit.Venv(t, root, "fastapi", "uvicorn")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	l.Close()
	file := filepath.Join(root, "main.py")
	testkit.Write(t, root, map[string]string{"main.py": "from fastapi import FastAPI\napp = FastAPI()\n\n@app.get('/')\ndef index(q: str):\n    answer = q * 2\n    return answer\n\ndef cli():\n    word = 'cli'\n    print(word)\n"})
	for _, c := range []struct {
		conf runconf.Config
		line int
		want string
	}{
		{runconf.Config{Name: "Web", Kind: "fastapi", Target: "main:app", Args: fmt.Sprintf("--port %d", port)}, 7, "'abab'"},
		{runconf.Config{Name: "cli", Kind: "script", Target: "main:cli"}, 11, "'cli'"},
	} {
		launch, err := runconf.Resolve(c.conf, root, "", i, runconf.Debug)
		if err != nil {
			t.Fatal(err)
		}
		d, _ := connect(t)
		d.launch("launch", launch.DebugArgs(true), file, c.line)
		if c.conf.Kind == "fastapi" {
			d.until("the server", func(message) bool { return strings.Contains(d.output, "running on") })
			go func() {
				if r, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/?q=ab", port)); err == nil {
					r.Body.Close()
				}
			}()
		}
		_, locals, line := d.locals(d.event("stopped"))
		if line != c.line || (locals["answer"] != c.want && locals["word"] != c.want) {
			t.Errorf("%s stopped at %d with %v", c.conf.Name, line, locals)
		}
		d.send("disconnect", map[string]any{"terminateDebuggee": true})
		select {
		case <-d.done:
		case <-time.After(10 * time.Second):
			t.Errorf("%s did not end", c.conf.Name)
		}
	}
}
