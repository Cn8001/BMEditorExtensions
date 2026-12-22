package lldbdap

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"bmeditor-c/internal/frame"
	"bmeditor-c/internal/settings"
)

// firstSeq numbers the relay's own requests, far above the editor's.
const firstSeq = 1 << 30

var errEnded = errors.New("the debug session ended")

// message is any DAP message, read as far as routing needs.
type message struct {
	Seq        int             `json:"seq"`
	Type       string          `json:"type"`
	Command    string          `json:"command"`
	Arguments  json.RawMessage `json:"arguments"`
	Event      string          `json:"event"`
	RequestSeq int             `json:"request_seq"`
	Success    bool            `json:"success"`
	Message    string          `json:"message"`
	Body       json.RawMessage `json:"body"`
}

// wanted is a breakpoint as the editor asks for it, a source's or a
// function's.
type wanted struct {
	Line         int    `json:"line"`
	Column       int    `json:"column"`
	Name         string `json:"name"`
	Condition    string `json:"condition"`
	HitCondition string `json:"hitCondition"`
	LogMessage   string `json:"logMessage"`
}

// breakpoint is one the relay set in LLDB.
type breakpoint struct {
	wanted
	path     string // "" for a function's
	id       int
	at       int // the line LLDB put it on
	verified bool
}

func (b *breakpoint) answer() map[string]any {
	a := map[string]any{"id": b.id, "verified": b.verified}
	if b.path != "" {
		a["line"], a["source"] = b.at, map[string]any{"name": filepath.Base(b.path), "path": b.path}
	}
	if !b.verified {
		a["message"] = "No code for it in the modules loaded so far."
	}
	return a
}

// session is what the launch or attach request settled.
type session struct {
	root    string
	unreal  bool
	program string // its file name, "" when unknown
	s       settings.Settings
}

// relay sits between the editor and lldb-dap.
type relay struct {
	editor, adapter *frame.Writer
	workspace       func(named string, dirs ...string) (string, settings.Settings)
	done            chan struct{} // closed when lldb-dap has gone

	// The editor's messages are handled one at a time, so only
	// readEditor's goroutine uses these.
	on     session
	files  map[string][]*breakpoint
	funcs  []*breakpoint
	warned map[string]bool
	game   []string // the game's own modules, listed once
	listed bool

	mu       sync.Mutex
	seq      int
	calls    map[int]chan message
	ids      map[int]*breakpoint
	launched bool
	held     []byte    // initialized, come before the launch
	stopped  bool      // the editor was told the program stopped
	logs     []message // stops at logpoints not yet logged
	logging  bool
	pause    bool // the editor asked to pause meanwhile
}

func newRelay(editor, adapter *frame.Writer, workspace func(string, ...string) (string, settings.Settings)) *relay {
	return &relay{editor: editor, adapter: adapter, workspace: workspace, done: make(chan struct{}),
		files: map[string][]*breakpoint{}, warned: map[string]bool{}, seq: firstSeq, calls: map[int]chan message{}, ids: map[int]*breakpoint{}}
}

// readEditor relays the editor's messages until its input ends.
func (r *relay) readEditor(in *bufio.Reader) {
	for {
		body, err := frame.Read(in)
		if err != nil {
			return
		}
		r.fromEditor(body)
	}
}

// readAdapter relays lldb-dap's messages until its output ends.
func (r *relay) readAdapter(in *bufio.Reader) {
	defer close(r.done)
	for {
		body, err := frame.Read(in)
		if err != nil {
			return
		}
		r.fromAdapter(body)
	}
}

func (r *relay) fromEditor(body []byte) {
	var m message
	_ = json.Unmarshal(body, &m)
	if m.Type != "request" {
		_ = r.adapter.Write(body)
		return
	}
	switch m.Command {
	case "launch", "attach":
		_ = r.adapter.Write(r.launch(body))
		r.mu.Lock()
		r.launched = true
		held := r.held
		r.held = nil
		r.mu.Unlock()
		if held != nil {
			_ = r.editor.Write(held)
		}
		return
	case "setBreakpoints":
		if r.setBreakpoints(m) {
			return
		}
	case "setFunctionBreakpoints":
		if r.setFunctionBreakpoints(m) {
			return
		}
	case "pause":
		r.mu.Lock()
		r.pause = r.logging
		r.mu.Unlock()
	case "continue", "next", "stepIn", "stepOut":
		r.mu.Lock()
		r.stopped = false
		r.mu.Unlock()
	}
	_ = r.adapter.Write(body)
}

// launch settles the session from a launch or attach request, and answers
// the request to send: with symbols on demand, when they are.
func (r *relay) launch(body []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var req map[string]any
	if dec.Decode(&req) != nil {
		return body
	}
	args, _ := req["arguments"].(map[string]any)
	if args == nil {
		return body
	}
	named, _ := args[WorkspaceArg].(string)
	delete(args, WorkspaceArg)
	program, _ := args["program"].(string)
	cwd, _ := args["cwd"].(string)
	dirs := []string{cwd}
	if program != "" {
		dirs = append(dirs, filepath.Dir(program))
		r.on.program = filepath.Base(program)
	}
	r.on.root, r.on.s = r.workspace(named, dirs...)
	r.on.unreal = slices.ContainsFunc(append(dirs, r.on.root), unreal)
	if r.on.s.LLDBSymbols == "ondemand" || r.on.s.LLDBSymbols == "auto" && r.on.unreal {
		// Before the user's own, which may set them back.
		theirs, _ := args["initCommands"].([]any)
		args["initCommands"] = append([]any{"settings set symbols.load-on-demand true", "settings set target.preload-symbols false"}, theirs...)
	}
	out, err := json.Marshal(req)
	if err != nil {
		return body
	}
	return out
}

// setBreakpoints sets a source's breakpoints in its module, and answers
// whether it did: false leaves them to lldb-dap, which looks in every one.
func (r *relay) setBreakpoints(m message) bool {
	if !r.on.unreal || !r.on.s.LLDBModuleBreakpoints {
		return false
	}
	var p struct {
		Source struct {
			Path string `json:"path"`
		} `json:"source"`
		Breakpoints []wanted `json:"breakpoints"`
	}
	if json.Unmarshal(m.Arguments, &p) != nil || p.Source.Path == "" {
		return false
	}
	path := p.Source.Path
	modules := moduleOf(path)
	if len(modules) == 0 {
		if len(p.Breakpoints) == 0 {
			return false
		}
		if r.search(filepath.Base(path), "No *.Build.cs is above it, so its module is not known.") {
			return false
		}
		r.respond(m, slices.Repeat([]any{skipped()}, len(p.Breakpoints)))
		return true
	}
	if header(path) {
		// Its inline code is in every module that includes it: the game's
		// are looked in too, not the engine's, which are far too many.
		if !r.listed {
			r.game, r.listed = projectModules(r.on.root), true
		}
		modules = append(modules, r.game...)
		if len(p.Breakpoints) > 0 {
			r.say(path, fmt.Sprintf("%s: a header's breakpoints are set in its own module and the game's, not in other engine modules that include it.", filepath.Base(path)))
		}
	}
	in := shlibs(modules, r.on.program, r.on.s.LLDBModules)
	set, answers := r.replace(r.files[path], p.Breakpoints, path, func(wanted) []string { return in })
	r.files[path] = set
	r.respond(m, answers)
	return true
}

// entries are where a program begins (the editor's F10 breaks on them).
var entries = []string{"main", "wmain", "WinMain", "wWinMain"}

// inModule is a function written with its module, as WinDbg does:
// RenderCore!FlushRenderingCommands. Not operator!=.
var inModule = regexp.MustCompile(`^([^!:\s]+)!([A-Za-z_~].*)$`)

// setFunctionBreakpoints sets those whose module is known in it, and
// leaves the others to lldb-dap.
func (r *relay) setFunctionBreakpoints(m message) bool {
	if !r.on.unreal || !r.on.s.LLDBModuleBreakpoints {
		return false
	}
	var p struct {
		Breakpoints []json.RawMessage `json:"breakpoints"`
	}
	if json.Unmarshal(m.Arguments, &p) != nil {
		return false
	}
	answers := make([]any, len(p.Breakpoints))
	in := map[string][]string{} // the libraries of each, by its name
	var ours []wanted
	var oursAt, nativeAt []int
	native := []json.RawMessage{}
	for i, raw := range p.Breakpoints {
		var w wanted
		_ = json.Unmarshal(raw, &w)
		if at := inModule.FindStringSubmatch(w.Name); at != nil {
			in[w.Name] = append(shlibs([]string{at[1]}, r.on.program, r.on.s.LLDBModules), at[1])
		} else if slices.Contains(entries, w.Name) && r.on.program != "" {
			in[w.Name] = []string{r.on.program}
		} else if r.search(w.Name, "Its module is not known; write it as Module!"+w.Name+" to look only there.") {
			native, nativeAt = append(native, raw), append(nativeAt, i)
			continue
		} else {
			answers[i] = skipped()
			continue
		}
		ours, oursAt = append(ours, w), append(oursAt, i)
	}
	set, got := r.replace(r.funcs, ours, "", func(w wanted) []string { return in[w.Name] })
	r.funcs = set
	for i, a := range got {
		answers[oursAt[i]] = a
	}
	// Always sent: it takes the ones set before out.
	res, err := r.call("setFunctionBreakpoints", map[string]any{"breakpoints": native})
	var body struct {
		Breakpoints []any `json:"breakpoints"`
	}
	if err == nil {
		_ = json.Unmarshal(res.Body, &body)
	}
	for i, at := range nativeAt {
		if i < len(body.Breakpoints) {
			answers[at] = body.Breakpoints[i]
		} else {
			answers[at] = map[string]any{"verified": false, "message": res.Message}
		}
	}
	r.respond(m, answers)
	return true
}

// search warns that what's module is not known, and answers whether every
// module is to be looked in, as the user set.
func (r *relay) search(what, why string) bool {
	if r.on.s.LLDBUnknownModule == "skip" {
		r.say(what, fmt.Sprintf("%s: the breakpoint is not set. %s (Settings › C/C++ › LLDB: breakpoint with no known module)", what, why))
		return false
	}
	r.say(what, fmt.Sprintf("%s: looking for the breakpoint in every module, which can take minutes and a lot of memory. %s (Settings › C/C++ › LLDB: breakpoint with no known module)", what, why))
	return true
}

func skipped() any {
	return map[string]any{"verified": false, "message": "Its module is not known; see the Debug Console."}
}

// replace makes the breakpoints set those of want: one there already stays,
// as finding it again can take LLDB seconds.
func (r *relay) replace(set []*breakpoint, want []wanted, path string, in func(wanted) []string) ([]*breakpoint, []any) {
	var gone []string
	kept := map[wanted]*breakpoint{}
	for _, b := range set {
		if slices.Contains(want, b.wanted) && kept[b.wanted] == nil {
			kept[b.wanted] = b
			continue
		}
		gone = append(gone, strconv.Itoa(b.id))
		r.mu.Lock()
		delete(r.ids, b.id)
		r.mu.Unlock()
	}
	if len(gone) > 0 {
		if _, err := r.command("breakpoint delete " + strings.Join(gone, " ")); err != nil {
			r.output("Taking breakpoints out: " + err.Error())
		}
	}
	var out []*breakpoint
	answers := make([]any, 0, len(want))
	for _, w := range want {
		b := kept[w]
		if b == nil {
			var err error
			if b, err = r.set(w, path, in(w)); err != nil {
				answers = append(answers, map[string]any{"verified": false, "line": w.Line, "message": err.Error()})
				continue
			}
			kept[w] = b
			out = append(out, b)
		} else if !slices.Contains(out, b) {
			out = append(out, b)
		}
		r.mu.Lock()
		answers = append(answers, b.answer())
		r.mu.Unlock()
	}
	return out, answers
}

var (
	made  = regexp.MustCompile(`(?m)^Breakpoint (\d+): (.*)$`)
	place = regexp.MustCompile(` at [^,]*?:(\d+)(?::\d+)?, address`)
)

// set sets one breakpoint in the modules named.
func (r *relay) set(w wanted, path string, in []string) (*breakpoint, error) {
	line := "breakpoint set -N dap"
	if path != "" {
		line += " --file " + quote(path) + " --line " + strconv.Itoa(w.Line)
		if w.Column > 0 {
			line += " --column " + strconv.Itoa(w.Column)
		}
	} else {
		name := w.Name
		if at := inModule.FindStringSubmatch(name); at != nil {
			name = at[2]
		}
		line += " --name " + quote(name)
	}
	for _, m := range in {
		line += " --shlib " + quote(m)
	}
	if w.Condition != "" {
		line += " --condition " + quote(w.Condition)
	}
	if n, err := strconv.Atoi(strings.TrimSpace(w.HitCondition)); err == nil && n > 1 {
		line += " --ignore-count " + strconv.Itoa(n-1)
	}
	out, err := r.command(line)
	if err != nil {
		return nil, err
	}
	got := made.FindStringSubmatch(out)
	if got == nil {
		return nil, fmt.Errorf("LLDB did not set it: %s", strings.TrimSpace(out))
	}
	id, _ := strconv.Atoi(got[1])
	b := &breakpoint{wanted: w, path: path, id: id, at: w.Line, verified: !strings.Contains(got[2], "no locations")}
	if at := place.FindStringSubmatch(got[2]); at != nil {
		b.at, _ = strconv.Atoi(at[1])
	}
	r.mu.Lock()
	r.ids[id] = b
	r.mu.Unlock()
	return b, nil
}

// quote is an argument of an LLDB command.
func quote(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ", `\`, `\\`, `"`, `\"`, "`", "\\`").Replace(s)
	return `"` + s + `"`
}

// command runs an LLDB command: the backquote says it is one, whatever a
// variable of the program is called.
func (r *relay) command(line string) (string, error) {
	res, err := r.call("evaluate", map[string]any{"expression": "`" + line, "context": "repl"})
	if err != nil {
		return "", err
	}
	var body struct {
		Result string `json:"result"`
	}
	_ = json.Unmarshal(res.Body, &body)
	for l := range strings.Lines(body.Result) {
		if why, ok := strings.CutPrefix(l, "error: "); ok {
			return "", errors.New(strings.TrimSpace(why))
		}
	}
	return body.Result, nil
}

// call sends lldb-dap a request of the relay's own and waits for the
// answer. Not from readAdapter's goroutine, which brings it.
func (r *relay) call(command string, args any) (message, error) {
	answer := make(chan message, 1)
	r.mu.Lock()
	r.seq++
	seq := r.seq
	r.calls[seq] = answer
	r.mu.Unlock()
	body, err := json.Marshal(map[string]any{"seq": seq, "type": "request", "command": command, "arguments": args})
	if err != nil {
		return message{}, err
	}
	if err := r.adapter.Write(body); err != nil {
		return message{}, err
	}
	select {
	case m := <-answer:
		if !m.Success {
			if m.Message == "" {
				m.Message = command + " failed"
			}
			return m, errors.New(m.Message)
		}
		return m, nil
	case <-r.done:
		return message{Message: errEnded.Error()}, errEnded
	}
}

func (r *relay) fromAdapter(body []byte) {
	var m message
	_ = json.Unmarshal(body, &m)
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case m.Type == "response":
		if answer, ok := r.calls[m.RequestSeq]; ok {
			delete(r.calls, m.RequestSeq)
			answer <- m
			return
		}
	case m.Event == "initialized" && !r.launched:
		// The editor sends the breakpoints on it, and which modules they
		// are in is settled by the launch.
		r.held = body
		return
	case m.Event == "breakpoint":
		body = r.changed(m, body)
	case m.Event == "continued":
		r.stopped = false
	case m.Event == "stopped":
		if r.logpoint(m) {
			r.logs = append(r.logs, m)
			if !r.logging {
				r.logging = true
				go r.log()
			}
			return
		}
		r.stopped = true
	}
	_ = r.editor.Write(body)
}

// changed gives a breakpoint event of one the relay set its file and the
// line the editor knows it by, which lldb-dap leaves out; the lock is held.
func (r *relay) changed(m message, body []byte) []byte {
	var p struct {
		Reason     string         `json:"reason"`
		Breakpoint map[string]any `json:"breakpoint"`
	}
	if json.Unmarshal(m.Body, &p) != nil {
		return body
	}
	id, _ := p.Breakpoint["id"].(float64)
	b := r.ids[int(id)]
	if b == nil || b.path == "" {
		return body
	}
	if v, ok := p.Breakpoint["verified"].(bool); ok {
		b.verified = v
	}
	p.Breakpoint["line"] = b.Line
	p.Breakpoint["source"] = map[string]any{"name": filepath.Base(b.path), "path": b.path}
	out, err := json.Marshal(map[string]any{"seq": m.Seq, "type": "event", "event": "breakpoint", "body": map[string]any{"reason": p.Reason, "breakpoint": p.Breakpoint}})
	if err != nil {
		return body
	}
	return out
}

// hits are the breakpoints a stop is at, and its thread.
func hits(m message) (ids []int, thread int) {
	var p struct {
		Hit    []int `json:"hitBreakpointIds"`
		Thread int   `json:"threadId"`
	}
	_ = json.Unmarshal(m.Body, &p)
	return p.Hit, p.Thread
}

// logpoint is whether a stop is only at logpoints the relay set; the lock
// is held.
func (r *relay) logpoint(m message) bool {
	ids, _ := hits(m)
	for _, id := range ids {
		if b := r.ids[id]; b == nil || b.LogMessage == "" {
			return false
		}
	}
	return len(ids) > 0
}

// log writes the messages of the logpoints the program stopped at, and
// lets it run on: LLDB's command has no logpoints, so they are breakpoints.
func (r *relay) log() {
	var last message
	for {
		r.mu.Lock()
		if len(r.logs) == 0 {
			break // with the lock
		}
		last = r.logs[0]
		r.logs = r.logs[1:]
		ids, thread := hits(last)
		var texts []string
		for _, id := range ids {
			if b := r.ids[id]; b != nil {
				texts = append(texts, b.LogMessage)
			}
		}
		r.mu.Unlock()
		if len(texts) == 0 {
			continue
		}
		var stack struct {
			Frames []struct {
				ID int `json:"id"`
			} `json:"stackFrames"`
		}
		if res, err := r.call("stackTrace", map[string]any{"threadId": thread, "levels": 1}); err == nil {
			_ = json.Unmarshal(res.Body, &stack)
		}
		for _, t := range texts {
			r.output(expand(t, func(expr string) string {
				if len(stack.Frames) == 0 {
					return "{" + expr + "}"
				}
				res, err := r.call("evaluate", map[string]any{"expression": expr, "frameId": stack.Frames[0].ID, "context": "watch"})
				if err != nil {
					return "<" + err.Error() + ">"
				}
				var v struct {
					Result string `json:"result"`
				}
				_ = json.Unmarshal(res.Body, &v)
				return v.Result
			}))
		}
	}
	defer r.mu.Unlock()
	_, thread := hits(last)
	pause := r.pause
	r.logging, r.pause = false, false
	switch {
	case r.stopped: // another thread stopped for the user
	case pause:
		r.stopped = true
		body, _ := json.Marshal(map[string]any{"seq": 0, "type": "event", "event": "stopped", "body": map[string]any{"reason": "pause", "threadId": thread, "allThreadsStopped": true}})
		_ = r.editor.Write(body)
	default:
		// Its answer is nobody's; the next stop may come before it.
		r.seq++
		r.calls[r.seq] = make(chan message, 1)
		body, _ := json.Marshal(map[string]any{"seq": r.seq, "type": "request", "command": "continue", "arguments": map[string]any{"threadId": thread}})
		_ = r.adapter.Write(body)
	}
}

var braces = regexp.MustCompile(`\{([^{}]+)\}`)

// expand fills in the {expressions} of a log message.
func expand(text string, value func(string) string) string {
	return braces.ReplaceAllStringFunc(text, func(s string) string { return value(s[1 : len(s)-1]) })
}

// respond answers the editor's request m with breakpoints.
func (r *relay) respond(m message, breakpoints []any) {
	if breakpoints == nil {
		breakpoints = []any{}
	}
	body, _ := json.Marshal(map[string]any{"seq": 0, "type": "response", "request_seq": m.Seq, "command": m.Command, "success": true, "body": map[string]any{"breakpoints": breakpoints}})
	_ = r.editor.Write(body)
}

// say writes text to the Debug Console, once a session for each what.
func (r *relay) say(what, text string) {
	if !r.warned[what] {
		r.warned[what] = true
		r.output(text)
	}
}

func (r *relay) output(text string) {
	body, _ := json.Marshal(map[string]any{"seq": 0, "type": "event", "event": "output", "body": map[string]any{"category": "console", "output": text + "\n"}})
	_ = r.editor.Write(body)
}
