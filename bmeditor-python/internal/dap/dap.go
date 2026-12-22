// Package dap is python-host's dap mode: the editor's Python debugger.
// It runs debugpy's adapter and relays it, for three things debugpy does
// not do here on its own: it is installed for the program's Python when a
// session first needs it; the program is started by the relay, on
// debugpy's asking (runInTerminal), so what is typed in the Debug Console
// reaches input(); and the program's output comes as it is written.
package dap

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"bmeditor-python/internal/frame"
	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/runconf"
	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/tools"
)

// capabilities are debugpy's answer to initialize. The editor gets it
// before debugpy runs: which Python runs it is known only at launch.
//
//go:embed capabilities.json
var capabilities []byte

type message struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	Command    string          `json:"command,omitempty"`
	Event      string          `json:"event,omitempty"`
	RequestSeq int             `json:"request_seq,omitempty"`
	Success    bool            `json:"success"`
	Message    string          `json:"message,omitempty"`
	Arguments  json.RawMessage `json:"arguments,omitempty"`
	Body       json.RawMessage `json:"body,omitempty"`
}

// StdinArg is the launch argument the editor names the program's input in
// (stdinArg in the manifest).
const StdinArg = "stdinFrom"

type relay struct {
	kit   func(settings.Settings) tools.Tools
	data  string
	out   *frame.Writer
	ctx   context.Context
	init  []byte // the editor's initialize
	inSeq int    // its seq

	mu      sync.Mutex
	adapter *exec.Cmd
	to      *frame.Writer
	stdin   string // the file the program reads its input from
	program *exec.Cmd
	over    chan struct{} // closed when the program's output has ended
}

func Run() error {
	data, err := settings.Data()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	return serve(os.Stdin, os.Stdout, data, func(s settings.Settings) tools.Tools {
		return tools.Tools{Data: data, UVPath: s.UVPath}
	})
}

func serve(in io.Reader, out io.Writer, data string, kit func(settings.Settings) tools.Tools) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &relay{kit: kit, data: data, out: frame.NewWriter(out), ctx: ctx}
	ended := make(chan struct{})
	var once sync.Once
	end := func() { once.Do(func() { close(ended) }) }
	msgs := make(chan []byte)
	go func() {
		br := bufio.NewReader(in)
		for {
			b, err := frame.Read(br)
			if err != nil {
				close(msgs)
				return
			}
			msgs <- b
		}
	}()
	defer r.kill()
	for {
		select {
		case <-ended:
			return nil
		case b, ok := <-msgs:
			if !ok {
				return nil
			}
			if err := r.fromEditor(b, end); err != nil {
				return err
			}
		}
	}
}

func (r *relay) kill() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range []*exec.Cmd{r.program, r.adapter} {
		if c != nil && c.Process != nil {
			proc.Kill(c)
		}
	}
}

func (r *relay) write(m message) {
	b, _ := json.Marshal(m)
	_ = r.out.Write(b)
}

func (r *relay) print(category, text string) {
	b, _ := json.Marshal(map[string]string{"category": category, "output": text})
	r.write(message{Type: "event", Event: "output", Body: b})
}

func (r *relay) refuse(m message, err error) {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"id": 1, "format": err.Error(), "showUser": true}})
	r.write(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Message: err.Error(), Body: b})
}

func (r *relay) fromEditor(body []byte, end func()) error {
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		return nil
	}
	r.mu.Lock()
	to := r.to
	r.mu.Unlock()
	switch {
	case m.Type == "request" && m.Command == "initialize":
		r.init, r.inSeq = body, m.Seq
		r.write(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Success: true, Body: capabilities})
		return nil
	case m.Type == "request" && (m.Command == "launch" || m.Command == "attach") && to == nil:
		if err := r.begin(m, end); err != nil {
			r.refuse(m, err)
		}
		return nil
	case to == nil && m.Type == "request":
		// Before launch there is nothing to ask; a disconnect is the end.
		r.write(message{Type: "response", RequestSeq: m.Seq, Command: m.Command, Success: true, Body: json.RawMessage("{}")})
		if m.Command == "disconnect" || m.Command == "terminate" {
			end()
		}
		return nil
	case to != nil:
		return to.Write(body)
	}
	return nil
}

// begin starts debugpy on the launch's Python and passes the launch on.
func (r *relay) begin(m message, end func()) error {
	args := map[string]any{}
	if err := json.Unmarshal(m.Arguments, &args); err != nil {
		return err
	}
	if c, ok := args["connect"].(map[string]any); ok && m.Command == "attach" {
		return r.connect(m, args, c, end)
	}
	python, set, err := r.python(args)
	if err != nil {
		return err
	}
	dir, err := r.kit(set).Debugpy(r.ctx, python.Minor, func(text string, _ int) { r.print("console", text+"\n") })
	if err != nil {
		return fmt.Errorf("debugpy could not be installed: %w", err)
	}
	if m.Command == "launch" {
		r.stdin, _ = args[StdinArg].(string)
		r.fill(args, python, set)
	} else if _, ok := args["justMyCode"]; !ok {
		args["justMyCode"] = set.JustMyCode
	}
	delete(args, StdinArg)
	// The editor follows one process: a child debugpy stopped at its start
	// would wait for a second session for ever.
	args["subProcess"] = false

	cmd := exec.Command(python.Path, "-m", "debugpy.adapter")
	cmd.Env = append(os.Environ(), "PYTHONPATH="+dir)
	cmd.Stderr = os.Stderr
	proc.Group(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r.mu.Lock()
	r.adapter = cmd
	r.mu.Unlock()
	return r.relay(m, args, stdin, stdout, func() { _ = cmd.Wait() }, end)
}

// connect talks to a program that waits for a debugger (python -m debugpy
// --listen, debugpy.listen()): behind that port is an adapter of its own.
func (r *relay) connect(m message, args, to map[string]any, end func()) error {
	host, _ := to["host"].(string)
	port, _ := to["port"].(float64)
	if host == "" {
		host = "127.0.0.1"
	}
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(r.ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(int(port))))
	if err != nil {
		return fmt.Errorf("nothing waits for a debugger there (start it with python -m debugpy --listen %d app.py): %w", int(port), err)
	}
	if _, ok := args["justMyCode"]; !ok {
		dir, _ := args["cwd"].(string)
		args["justMyCode"] = settings.Load(r.data, settings.Above(r.data, dir)).JustMyCode
	}
	args["subProcess"] = false
	return r.relay(m, args, conn, conn, func() { conn.Close() }, end)
}

// relay sends the held initialize and the launch m, and passes on what
// comes back. over cleans up once nothing more comes; end ends the session.
func (r *relay) relay(m message, args map[string]any, w io.Writer, rd io.Reader, over, end func()) error {
	to := frame.NewWriter(w)
	r.mu.Lock()
	r.to = to
	r.mu.Unlock()
	go func() {
		br := bufio.NewReader(rd)
		for {
			b, err := frame.Read(br)
			if err != nil {
				break
			}
			r.fromAdapter(b, end)
		}
		over()
		end()
	}()
	var init map[string]any
	_ = json.Unmarshal(r.init, &init)
	if a, _ := init["arguments"].(map[string]any); a != nil {
		a["supportsRunInTerminalRequest"] = true
	}
	b, _ := json.Marshal(init)
	if err := to.Write(b); err != nil {
		return err
	}
	m.Arguments, _ = json.Marshal(args)
	b, _ = json.Marshal(m)
	return to.Write(b)
}

// python is the interpreter the launch names, else the project's.
func (r *relay) python(args map[string]any) (interp.Interpreter, settings.Settings, error) {
	dir, _ := args["cwd"].(string)
	if dir == "" {
		dir, _ = os.Getwd()
	}
	root := settings.Above(r.data, dir)
	set := settings.Load(r.data, root)
	path := set.Interpreter
	switch p := args["python"].(type) {
	case string:
		path = p
	case []any:
		if len(p) > 0 {
			path, _ = p[0].(string)
		}
	}
	i, err := interp.Pick(r.ctx, root, path)
	return i, set, err
}

// fill completes a launch the editor made itself (F5 on a file, in a
// folder that is not a Python project).
func (r *relay) fill(args map[string]any, i interp.Interpreter, set settings.Settings) {
	args["console"] = "integratedTerminal"
	if _, ok := args["python"]; !ok {
		args["python"] = []string{i.Path}
	}
	if _, ok := args["justMyCode"]; !ok {
		args["justMyCode"] = set.JustMyCode
	}
	// The editor gives a project's arguments as text or a list, and its
	// environment as an object or a list of NAME=value.
	if s, ok := args["args"].(string); ok {
		if list, err := runconf.Split(s); err == nil {
			args["args"] = list
		}
	}
	env := map[string]any{}
	switch e := args["env"].(type) {
	case map[string]any:
		env = e
	case []any:
		for _, kv := range e {
			if s, ok := kv.(string); ok {
				k, v, _ := strings.Cut(s, "=")
				env[k] = v
			}
		}
	}
	for _, kv := range runconf.BaseEnv(i) {
		k, v, _ := strings.Cut(kv, "=")
		if _, ok := env[k]; !ok {
			env[k] = v
		}
	}
	args["env"] = env
	if _, ok := args["cwd"]; !ok {
		if p, _ := args["program"].(string); p != "" {
			args["cwd"] = filepath.Dir(p)
		}
	}
}

func (r *relay) fromAdapter(body []byte, end func()) {
	var m message
	if json.Unmarshal(body, &m) != nil {
		return
	}
	switch {
	case m.Type == "response" && m.Command == "initialize" && m.RequestSeq == r.inSeq:
		if !m.Success {
			r.print("important", "debugpy: "+m.Message+"\n")
		}
		return
	case m.Type == "response" && m.Command == "disconnect":
		_ = r.out.Write(body)
		end() // debugpy's adapter would wait for another client
		return
	case m.Type == "request" && m.Command == "runInTerminal":
		answer := message{Seq: 1 << 20, Type: "response", RequestSeq: m.Seq, Command: m.Command, Success: true}
		if pid, err := r.start(m.Arguments); err != nil {
			answer.Success, answer.Message = false, err.Error()
		} else {
			answer.Body, _ = json.Marshal(map[string]int{"processId": pid})
		}
		b, _ := json.Marshal(answer)
		_ = r.to.Write(b)
		return
	case m.Event == "output":
		var o struct {
			Category string `json:"category"`
		}
		if json.Unmarshal(m.Body, &o) == nil && o.Category == "telemetry" {
			return
		}
	case m.Event == "debugpySockets", m.Event == "debugpyWaitingForServer":
		return
	case m.Event == "exited", m.Event == "terminated":
		// What the program printed last comes before its end.
		r.mu.Lock()
		over := r.over
		r.mu.Unlock()
		if over != nil {
			select {
			case <-over:
			case <-time.After(2 * time.Second):
			}
		}
	}
	_ = r.out.Write(body)
}

// start runs the program for debugpy: its launcher, which starts the program.
func (r *relay) start(raw json.RawMessage) (int, error) {
	var a struct {
		Args []string           `json:"args"`
		Cwd  string             `json:"cwd"`
		Env  map[string]*string `json:"env"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return 0, err
	}
	if len(a.Args) == 0 {
		return 0, errors.New("nothing to start")
	}
	cmd := exec.Command(a.Args[0], a.Args[1:]...)
	cmd.Dir = a.Cwd
	cmd.Env = os.Environ()
	for k, v := range a.Env {
		if v != nil {
			cmd.Env = append(cmd.Env, k+"="+*v)
		}
	}
	proc.Group(cmd)
	if r.stdin != "" {
		f, err := os.OpenFile(r.stdin, os.O_RDONLY, 0)
		if err != nil {
			r.print("console", "The program has no input: "+err.Error()+"\n")
		} else {
			cmd.Stdin = f
			defer f.Close()
		}
	}
	wait, err := proc.StartPiped(cmd, r.print)
	if err != nil {
		return 0, err
	}
	over := make(chan struct{})
	r.mu.Lock()
	r.program, r.over = cmd, over
	r.mu.Unlock()
	go func() {
		_ = wait()
		r.mu.Lock()
		r.program = nil
		r.mu.Unlock()
		close(over)
	}()
	return cmd.Process.Pid, nil
}
