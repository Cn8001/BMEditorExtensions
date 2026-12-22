package lsp

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"bmeditor-python/internal/frame"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/tools"
)

// RestartMethod is the request the frontend sends (api.lsp.request) after a
// change the servers read only at their start: another interpreter, new
// packages, settings.
const RestartMethod = "bmeditor/restart"

// InstalledMethod is the notification that the servers were installed.
const InstalledMethod = "bmeditor/pythonToolsInstalled"

const (
	contentModified = -32801 // LSP: the answer would be out of date; the editor drops it
	requestFailed   = -32803
	crashLimit      = 3
	crashWindow     = 3 * time.Minute
	installTimeout  = 30 * time.Minute
)

// capabilities are what the two servers offer together, as they answer
// initialize at the versions installed. The editor gets this at once: it
// waits only seconds, and a first install takes longer.
//
//go:embed capabilities.json
var capabilities []byte

type config struct {
	settings.Settings
	Root   string
	Python string // the interpreter, "" when there is none
}

type servers struct {
	types []string // basedpyright's command
	ruff  string   // Ruff's program
}

type options struct {
	log       io.Writer
	config    func(context.Context) config
	installed func(config) bool
	servers   func(context.Context, config, tools.Progress) (servers, error)
}

type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  json.RawMessage `json:"error"`
}

func parse(body []byte) message {
	var m message
	_ = json.Unmarshal(body, &m)
	if bytes.Equal(m.ID, []byte("null")) {
		m.ID = nil
	}
	return m
}

// child is one server's process.
type child struct {
	name   string // types or ruff
	cmd    *exec.Cmd
	to     *frame.Writer
	inited chan struct{} // closed when it has answered initialize
	exited chan struct{}
}

// request is one of the editor's the servers owe an answer to. A code
// action goes to both, and is answered when both have.
type request struct {
	id      json.RawMessage
	method  string
	waiting int
	actions []json.RawMessage
}

type relay struct {
	out  *frame.Writer
	o    options
	init map[string]any // the editor's initialize params, for the servers
	ctx  context.Context

	mu       sync.Mutex
	cfg      config
	ruff     string
	children map[string]*child // by name; those of the current generation
	gen      int
	ready    bool
	busy     bool // installing: requests are refused, not held
	dead     string
	docs     docs
	queue    [][]byte            // requests held until the servers are ready
	pending  map[string]*request // by the id the servers see
	own      int
	diags    map[string]map[string][]json.RawMessage // uri, server
	crashes  []time.Time
}

func serve(in *bufio.Reader, out *frame.Writer, first []byte, o options) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &relay{out: out, o: o, ctx: ctx, children: map[string]*child{}, docs: docs{}, pending: map[string]*request{}, diags: map[string]map[string][]json.RawMessage{}}
	m := parse(first)
	r.init = initParams(m.Params)
	r.answer(m.ID, map[string]any{"capabilities": json.RawMessage(capabilities), "serverInfo": map[string]any{"name": "basedpyright and Ruff"}})
	go r.start()
	for {
		body, err := frame.Read(in)
		if err != nil || r.fromEditor(body) {
			break
		}
	}
	cancel()
	r.mu.Lock()
	r.gen++
	old := r.children
	r.children = map[string]*child{}
	r.mu.Unlock()
	end(old)
	return nil
}

// initParams are the editor's, with what would change how the servers work
// taken out: with pull diagnostics Ruff would publish none, and with the
// editor watching files (it says yes and does not) neither server would.
func initParams(raw json.RawMessage) map[string]any {
	var p map[string]any
	if json.Unmarshal(raw, &p) != nil || p == nil {
		p = map[string]any{}
	}
	caps, _ := p["capabilities"].(map[string]any)
	if caps == nil {
		caps = map[string]any{}
		p["capabilities"] = caps
	}
	section := func(name string) map[string]any {
		s, _ := caps[name].(map[string]any)
		if s == nil {
			s = map[string]any{}
			caps[name] = s
		}
		return s
	}
	delete(section("textDocument"), "diagnostic")
	ws := section("workspace")
	delete(ws, "didChangeWatchedFiles")
	delete(ws, "diagnostics")
	ws["configuration"], ws["workspaceFolders"] = true, true
	section("general")["positionEncodings"] = []string{"utf-16"}
	p["processId"] = nil
	if uri, _ := p["rootUri"].(string); uri != "" && p["workspaceFolders"] == nil {
		p["workspaceFolders"] = []any{map[string]any{"uri": uri, "name": filepath.Base(uriPath(uri))}}
	}
	return p
}

// rootOf is the folder of the editor's initialize request.
func rootOf(body []byte) string {
	var p struct {
		RootURI  string `json:"rootUri"`
		RootPath string `json:"rootPath"`
	}
	_ = json.Unmarshal(parse(body).Params, &p)
	if r := uriPath(p.RootURI); r != "" {
		return r
	}
	return p.RootPath
}

func (r *relay) answer(id json.RawMessage, result any) {
	r.write(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
}

func (r *relay) fail(id json.RawMessage, code int, message string) {
	r.write(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": message}})
}

func (r *relay) notify(method string, params any) {
	r.write(map[string]any{"jsonrpc": "2.0", "method": method, "params": params})
}

func (r *relay) write(v any) {
	if b, err := json.Marshal(v); err == nil {
		_ = r.out.Write(b)
	}
}

func (r *relay) say(kind int, message string) {
	r.notify("window/showMessage", map[string]any{"type": kind, "message": message})
}

func end(children map[string]*child) {
	for _, c := range children {
		proc.Kill(c.cmd)
	}
	for _, c := range children {
		<-c.exited
	}
}

// start ends the servers there are and starts them on the settings and the
// interpreter as they are now, with the open documents.
func (r *relay) start() {
	r.mu.Lock()
	r.gen++
	gen := r.gen
	old := r.children
	r.children, r.ready, r.dead = map[string]*child{}, false, ""
	for k, q := range r.pending {
		delete(r.pending, k)
		r.fail(q.id, contentModified, "the language server starts again")
	}
	r.mu.Unlock()
	end(old)

	current := func() bool { // the lock is held
		return r.gen == gen
	}
	cfg := r.o.config(r.ctx)
	installing := !r.o.installed(cfg)
	if installing {
		r.mu.Lock()
		if !current() {
			r.mu.Unlock()
			return
		}
		r.busy = true
		held := r.queue
		r.queue = nil
		r.mu.Unlock()
		for _, b := range held {
			r.fail(parse(b).ID, contentModified, "the language server is being installed")
		}
	}
	sv, err := r.install(cfg, installing)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !current() {
		return
	}
	r.busy = false
	if err != nil {
		if r.ctx.Err() == nil {
			fmt.Fprintln(r.o.log, "python: install the language server:", err)
			r.die("The Python language server could not be installed. See Output, then run Python: Restart Language Server.")
		}
		return
	}
	r.cfg, r.ruff = cfg, sv.ruff
	commands := map[string][]string{"types": sv.types}
	if cfg.Ruff {
		commands["ruff"] = []string{sv.ruff, "server"}
	}
	for name, argv := range commands {
		c, err := r.spawn(name, argv, gen)
		if err != nil {
			fmt.Fprintf(r.o.log, "python: start %s: %v\n", name, err)
			r.die("The Python language server did not start. See Output.")
			return
		}
		r.children[name] = c
	}
	params := map[string]any{}
	for k, v := range r.init {
		params[k] = v
	}
	started := make([]*child, 0, 2)
	for _, c := range r.children {
		if c.name == "ruff" {
			params["initializationOptions"] = map[string]any{"settings": map[string]any{"logLevel": "error"}}
		} else {
			delete(params, "initializationOptions")
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "init", "method": "initialize", "params": params})
		_ = c.to.Write(body)
		started = append(started, c)
	}
	go r.finish(gen, started, installing)
}

// finish waits for the servers' answers, then gives them the documents and
// the requests held for them.
func (r *relay) finish(gen int, started []*child, installed bool) {
	for _, c := range started {
		select {
		case <-c.inited:
		case <-c.exited:
			return // ended counts it
		case <-r.ctx.Done():
			return
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gen != gen {
		return
	}
	for _, c := range started {
		_ = c.to.Write([]byte(`{"jsonrpc":"2.0","method":"initialized","params":{}}`))
		_ = c.to.Write([]byte(`{"jsonrpc":"2.0","method":"workspace/didChangeConfiguration","params":{"settings":null}}`))
	}
	for uri, d := range r.docs {
		r.both(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
			"textDocument": map[string]any{"uri": uri, "languageId": "python", "version": d.Version, "text": d.Text}}})
	}
	r.ready = true
	held := r.queue
	r.queue = nil
	for _, b := range held {
		r.route(parse(b))
	}
	if gen > 1 || installed {
		r.own++
		r.write(map[string]any{"jsonrpc": "2.0", "id": "bm-refresh-" + strconv.Itoa(r.own), "method": "workspace/semanticTokens/refresh"})
	}
	if installed {
		r.notify(InstalledMethod, map[string]any{})
	}
}

// die refuses requests until the next start; the lock is held.
func (r *relay) die(message string) {
	r.dead = message
	for _, b := range r.queue {
		r.fail(parse(b).ID, requestFailed, message)
	}
	r.queue = nil
	r.say(1, message)
}

func (r *relay) install(cfg config, show bool) (servers, error) {
	const token = "bmeditor-python-install"
	progress := func(v map[string]any) {
		if show {
			r.notify("$/progress", map[string]any{"token": token, "value": v})
		}
	}
	progress(map[string]any{"kind": "begin", "title": "Python language server", "message": "installing"})
	defer progress(map[string]any{"kind": "end"})
	ctx, cancel := context.WithTimeout(r.ctx, installTimeout)
	defer cancel()
	last := ""
	return r.o.servers(ctx, cfg, func(text string, pct int) {
		v := map[string]any{"kind": "report", "message": text}
		if pct >= 0 {
			v["percentage"] = pct
			v["message"] = fmt.Sprintf("%s (%d%%)", text, pct)
		}
		if show && text != last {
			last = text
			fmt.Fprintln(r.o.log, text)
		}
		progress(v)
	})
}

func (r *relay) spawn(name string, argv []string, gen int) (*child, error) {
	cmd := exec.Command(argv[0], argv[1:]...)
	if r.cfg.Root != "" {
		cmd.Dir = r.cfg.Root
	}
	cmd.Stderr = r.o.log
	proc.Group(cmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &child{name: name, cmd: cmd, to: frame.NewWriter(stdin), inited: make(chan struct{}), exited: make(chan struct{})}
	go func() {
		br := bufio.NewReaderSize(stdout, 64<<10)
		for {
			body, err := frame.Read(br)
			if err != nil {
				break
			}
			r.fromServer(c, gen, body)
		}
		_ = cmd.Wait()
		close(c.exited)
		r.ended(name, gen)
	}()
	return c, nil
}

// ended starts the servers again after a crash, a few times.
func (r *relay) ended(name string, gen int) {
	r.mu.Lock()
	if r.gen != gen || r.dead != "" {
		r.mu.Unlock()
		return
	}
	now := time.Now()
	r.crashes = append(slices.DeleteFunc(r.crashes, func(t time.Time) bool { return now.Sub(t) > crashWindow }), now)
	fmt.Fprintf(r.o.log, "python: %s stopped\n", name)
	if len(r.crashes) > crashLimit {
		r.ready = false
		for k, q := range r.pending {
			delete(r.pending, k)
			r.fail(q.id, requestFailed, "the language server stopped")
		}
		r.die("The Python language server keeps stopping. See Output, then run Python: Restart Language Server.")
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()
	r.start()
}

// fromEditor handles one message of the editor's; true ends the relay.
func (r *relay) fromEditor(body []byte) bool {
	m := parse(body)
	switch m.Method {
	case "exit":
		return true
	case "shutdown":
		r.answer(m.ID, nil)
		return false
	case "initialized":
		return false // start sends it when the servers are up
	case RestartMethod:
		r.mu.Lock()
		busy := r.busy
		r.crashes = nil
		if !busy { // what is asked from here on waits for the new servers
			r.ready, r.dead = false, ""
		}
		r.mu.Unlock()
		if !busy { // an install starts them when it is done
			go r.start()
		}
		r.answer(m.ID, nil)
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case m.Method == "" && m.ID != nil:
		r.reply(m, body)
	case m.ID == nil:
		r.notification(m, body)
	case r.dead != "":
		r.fail(m.ID, requestFailed, r.dead)
	case r.busy:
		r.fail(m.ID, contentModified, "the language server is being installed")
	case !r.ready:
		r.queue = append(r.queue, body)
	default:
		r.route(m)
	}
	return false
}

// reply passes the editor's answer to the server that asked: the id says
// which, as "types:<its id>".
func (r *relay) reply(m message, body []byte) {
	var id string
	if json.Unmarshal(m.ID, &id) != nil {
		return
	}
	name, raw, ok := strings.Cut(id, ":")
	c := r.children[name]
	if !ok || c == nil {
		return
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(body, &v) != nil {
		return
	}
	v["id"] = json.RawMessage(raw)
	b, _ := json.Marshal(v)
	_ = c.to.Write(b)
}

func (r *relay) notification(m message, body []byte) {
	if m.Method == "$/cancelRequest" {
		var p struct {
			ID json.RawMessage `json:"id"`
		}
		_ = json.Unmarshal(m.Params, &p)
		for id, q := range r.pending {
			if bytes.Equal(q.id, p.ID) {
				r.both(map[string]any{"jsonrpc": "2.0", "method": m.Method, "params": map[string]any{"id": id}})
			}
		}
		return
	}
	r.docs.track(m.Method, m.Params)
	if m.Method == "textDocument/didClose" {
		delete(r.diags, docURI(m.Params))
	}
	if !r.ready {
		return // finish opens the documents as they are by then
	}
	for _, c := range r.children {
		_ = c.to.Write(body)
	}
}

func docURI(params json.RawMessage) string {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	_ = json.Unmarshal(params, &p)
	return p.TextDocument.URI
}

func (r *relay) both(v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	for _, c := range r.children {
		_ = c.to.Write(b)
	}
}

// tagged is a code action's data on its way through the editor: which
// server resolves it, and the data as that server gave it.
type tagged struct {
	Server string          `json:"bmServer"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// route sends a request to the server that serves it; the lock is held.
func (r *relay) route(m message) {
	params, to := m.Params, []string{"types"}
	var own []json.RawMessage // code actions of the relay's
	switch m.Method {
	case "textDocument/formatting":
		r.format(m)
		return
	case "textDocument/codeAction":
		own = installs(params)
		if r.children["ruff"] != nil {
			to = []string{"types", "ruff"}
		}
	case "codeAction/resolve":
		var action map[string]json.RawMessage
		var t tagged
		if json.Unmarshal(params, &action) == nil && json.Unmarshal(action["data"], &t) == nil && t.Server != "" {
			to = []string{t.Server}
			if delete(action, "data"); t.Data != nil {
				action["data"] = t.Data
			}
			params, _ = json.Marshal(action)
		}
		if to[0] == "types" { // basedpyright's actions come whole
			r.answer(m.ID, json.RawMessage(params))
			return
		}
	case "workspace/executeCommand":
		var p struct {
			Command   string            `json:"command"`
			Arguments []json.RawMessage `json:"arguments"`
		}
		_ = json.Unmarshal(params, &p)
		if p.Command == installCommand {
			if len(p.Arguments) == 1 {
				r.notify(InstallMethod, p.Arguments[0])
			}
			r.answer(m.ID, nil)
			return
		}
		if strings.HasPrefix(p.Command, "ruff.") {
			to = []string{"ruff"}
		}
	}
	q := &request{id: m.ID, method: m.Method, actions: own}
	r.own++
	id := "bm-" + strconv.Itoa(r.own)
	v := map[string]any{"jsonrpc": "2.0", "id": id, "method": m.Method}
	if params != nil {
		v["params"] = params
	}
	body, _ := json.Marshal(v)
	for _, name := range to {
		if c := r.children[name]; c != nil {
			q.waiting++
			_ = c.to.Write(body)
		}
	}
	if q.waiting == 0 {
		r.answer(m.ID, nil)
		return
	}
	r.pending[id] = q
}

// format answers with Ruff's formatting; the lock is held.
func (r *relay) format(m message) {
	d := r.docs[docURI(m.Params)]
	if d == nil || !r.cfg.Ruff {
		r.answer(m.ID, nil)
		return
	}
	text, file, organize, ruff := d.Text, uriPath(docURI(m.Params)), r.cfg.Organize, r.ruff
	go func() {
		out, err := format(r.ctx, ruff, file, text, organize)
		if err != nil {
			// Mostly code that does not parse yet, which Problems shows.
			fmt.Fprintln(r.o.log, "ruff:", err)
			r.fail(m.ID, requestFailed, err.Error())
			return
		}
		r.answer(m.ID, edits(text, out))
	}()
}

func (r *relay) fromServer(c *child, gen int, body []byte) {
	m := parse(body)
	if m.Method == "" && string(m.ID) == `"init"` {
		if m.Error != nil {
			fmt.Fprintf(r.o.log, "python: %s refused to start: %s\n", c.name, m.Error)
			proc.Kill(c.cmd)
			return
		}
		close(c.inited)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.gen != gen {
		return
	}
	switch {
	case m.Method == "":
		r.answered(c, m)
	case m.ID != nil:
		r.asked(c, m, body)
	case m.Method == "textDocument/publishDiagnostics":
		r.publish(c, m)
	case m.Method == "window/logMessage":
		var p struct {
			Type    int    `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(m.Params, &p) == nil && p.Type == 1 {
			p.Message = explain(p.Message)
			fmt.Fprintf(r.o.log, "%s: %s\n", c.name, p.Message)
		}
	case strings.HasPrefix(m.Method, "pyright/"):
	default:
		_ = r.out.Write(body)
	}
}

var noVenv = regexp.MustCompile(`venv (\S+) subdirectory not found in venv path`)

// explain says what to do about an environment that the project's pyright
// settings name and that was not made yet: a fresh clone, not a fault.
func explain(message string) string {
	if m := noVenv.FindStringSubmatch(message); m != nil {
		return "the project's settings name the environment " + m[1] + ", which is not there yet. Create it in the Python panel (uv sync in a uv project); until then imports of its packages are not found."
	}
	return message
}

func (r *relay) answered(c *child, m message) {
	var id string
	_ = json.Unmarshal(m.ID, &id)
	q := r.pending[id]
	if q == nil {
		return
	}
	if q.method != "textDocument/codeAction" {
		delete(r.pending, id)
		if m.Error != nil {
			r.write(map[string]any{"jsonrpc": "2.0", "id": q.id, "error": m.Error})
			return
		}
		r.answer(q.id, m.Result)
		return
	}
	var list []map[string]json.RawMessage
	_ = json.Unmarshal(m.Result, &list)
	for _, a := range list {
		if d, ok := a["data"]; ok {
			a["data"], _ = json.Marshal(tagged{c.name, d})
		}
		// Ruff sorts imports when it is on; two ways to would be one too many.
		if c.name == "types" && r.cfg.Ruff && strings.Contains(string(a["kind"]), "organizeImports") {
			continue
		}
		b, _ := json.Marshal(a)
		q.actions = append(q.actions, b)
	}
	if q.waiting--; q.waiting > 0 {
		return
	}
	delete(r.pending, id)
	if q.actions == nil {
		q.actions = []json.RawMessage{}
	}
	r.answer(q.id, q.actions)
}

// asked is a server's request. Settings are answered here: the editor
// knows none. The rest goes to the editor under an id that names the server.
func (r *relay) asked(c *child, m message, body []byte) {
	reply := func(result any) {
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
		_ = c.to.Write(b)
	}
	switch m.Method {
	case "workspace/configuration":
		var p struct {
			Items []struct {
				Section string `json:"section"`
			} `json:"items"`
		}
		_ = json.Unmarshal(m.Params, &p)
		out := make([]any, len(p.Items))
		for i, it := range p.Items {
			out[i] = r.cfg.section(it.Section)
		}
		reply(out)
		return
	case "client/registerCapability", "client/unregisterCapability":
		reply(nil)
		return
	}
	var v map[string]json.RawMessage
	if json.Unmarshal(body, &v) != nil {
		return
	}
	v["id"], _ = json.Marshal(c.name + ":" + string(m.ID))
	b, _ := json.Marshal(v)
	_ = r.out.Write(b)
}

// section is what a server gets for one section of the settings.
func (c config) section(name string) any {
	extra := c.ExtraPaths
	if extra == nil {
		extra = []string{}
	}
	analysis := map[string]any{
		"typeCheckingMode":       c.TypeChecking,
		"diagnosticMode":         "openFilesOnly",
		"autoImportCompletions":  true,
		"autoSearchPaths":        true,
		"useLibraryCodeForTypes": true,
		"extraPaths":             extra,
		"autoFormatStrings":      true,
		"inlayHints": map[string]any{
			"variableTypes": c.InlayHints, "callArgumentNames": c.InlayHints, "callArgumentNamesMatching": false,
			"functionReturnTypes": c.InlayHints, "genericTypes": false,
		},
	}
	switch name {
	case "python":
		return map[string]any{"pythonPath": c.Python, "analysis": analysis}
	case "python.analysis", "basedpyright.analysis":
		return analysis
	case "basedpyright":
		return map[string]any{"analysis": analysis, "disableOrganizeImports": c.Ruff}
	}
	return map[string]any{}
}

type published struct {
	URI         string            `json:"uri"`
	Version     *int              `json:"version,omitempty"`
	Diagnostics []json.RawMessage `json:"diagnostics"`
}

// publish keeps a server's diagnostics of a file and sends both's: the
// editor takes each notification as all there is.
func (r *relay) publish(c *child, m message) {
	var p published
	if json.Unmarshal(m.Params, &p) != nil {
		return
	}
	by := r.diags[p.URI]
	if by == nil {
		by = map[string][]json.RawMessage{}
		r.diags[p.URI] = by
	}
	by[c.name] = p.Diagnostics
	r.notify(m.Method, published{p.URI, p.Version, merge(by["types"], by["ruff"])})
}

type place struct {
	Range rng             `json:"range"`
	Code  json.RawMessage `json:"code"`
	Tags  []int           `json:"tags"`
}

// merge leaves out basedpyright's fading of a name Ruff reports as unused.
func merge(types, ruff []json.RawMessage) []json.RawMessage {
	unused := map[int]bool{}
	for _, d := range ruff {
		var p place
		if json.Unmarshal(d, &p) == nil && (strings.Contains(string(p.Code), "F401") || strings.Contains(string(p.Code), "F841")) {
			unused[p.Range.Start.Line] = true
		}
	}
	out := []json.RawMessage{}
	for _, d := range types {
		var p place
		if json.Unmarshal(d, &p) == nil && slices.Contains(p.Tags, 1) && unused[p.Range.Start.Line] {
			continue
		}
		out = append(out, d)
	}
	return append(out, ruff...)
}
