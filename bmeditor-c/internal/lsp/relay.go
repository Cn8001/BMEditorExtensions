package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"bmeditor-c/internal/frame"
)

// RestartMethod is the request the frontend sends (api.lsp.request) after
// a change clangd reads only at its start: its settings, the configuration
// whose database it reads.
const RestartMethod = "bmeditor/restart"

const (
	contentModified = -32801 // LSP: the answer would be out of date; the editor drops it
	requestFailed   = -32803
	crashLimit      = 3 // restarts after a crash within crashWindow
	crashWindow     = 3 * time.Minute
	editorLimit     = 100 // the items a completion shows, as clangd's default limit
)

type options struct {
	launch func() (*exec.Cmd, error)
	log    io.Writer // the extension's stderr: Output in the editor
	// inactive asks clangd for the inactive preprocessor regions.
	inactive bool
	// install, when set, installs clangd first: there is none yet.
	install func(ctx context.Context, progress func(done, total int64)) error
	version string // of the clangd install installs
	// prepare, when set, runs beside clangd's start; when it answers true
	// (it wrote the compilation database) clangd starts again to read it.
	prepare func() bool
	// parseAfter is how long a parse runs before the status bar shows it.
	parseAfter time.Duration
	// userLimit is set when the user's clangd arguments give
	// --limit-results: completion asks for no other limit.
	userLimit bool
	// status, when set, is the clangdStatus setting, read as each piece of
	// work begins, so a change needs no restart: all, file, index or none.
	status func() string
}

// shows is whether the status bar shows this kind of work: file or index.
func (o options) shows(kind string) bool {
	if o.status == nil {
		return true
	}
	s := o.status()
	return s == kind || s != "file" && s != "index" && s != "none"
}

// message is any JSON-RPC message, read as far as routing needs.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

func parse(body []byte) message {
	var m message
	_ = json.Unmarshal(body, &m)
	if bytes.Equal(m.ID, []byte("null")) {
		m.ID = nil
	}
	return m
}

// clangd is one clangd process.
type clangd struct {
	cmd *exec.Cmd
	to  *frame.Writer
	in  io.Closer
	gen int
	// exited is closed once the process has ended.
	exited chan struct{}
}

// relay sits between the editor and clangd. Its one lock orders everything
// that routes a message, so a restart sees a consistent state.
type relay struct {
	out *frame.Writer
	o   options

	mu           sync.Mutex
	clangd       *clangd
	gen          int
	init         []byte // the initialize request, rewritten
	inited       []byte // the editor's initialized notification
	docs         docs
	pending      map[string]json.RawMessage // the editor's requests clangd owes an answer, by id
	completing   map[string]completion      // which of them are completions
	signings     map[string]*signing        // which are signature helps whose callee clangd is asked about
	hovers       map[string]string          // the relay's own hovers for them: the signature help's id, by hover id
	own          int                        // the relay's own requests sent
	refreshes    bool                       // the editor asks for semantic tokens again when told to
	refreshed    int                        // refresh requests sent
	asks         map[string]bool            // clangd's requests the editor owes an answer
	parsing      map[string]bool            // documents whose parse the status bar shows
	pendingParse map[string]int             // documents whose parse shows once parseAfter has passed, by turn
	parseStates  map[string]string          // what clangd last said it does with a document
	parseTurn    int
	index        string   // the title the background index's progress shows, "" when it does not
	ready        bool     // the clangd of this generation is initialized
	queue        [][]byte // the editor's messages held until it is
	shutdown     bool     // the editor asked clangd to shut down
	crashes      []time.Time
	dead         bool          // clangd stopped too often: requests are refused
	installing   bool          // clangd is being installed
	set          chan struct{} // closed when the editor's initialized comes
	done         chan struct{} // closed when serve returns
	closed       bool
}

func key(id json.RawMessage) string { return string(id) }

// serve relays until the editor's input ends or clangd exits after the
// editor's exit. first is the editor's initialize request.
func serve(in *bufio.Reader, out *frame.Writer, first []byte, o options) error {
	r := &relay{out: out, o: o, docs: docs{}, pending: map[string]json.RawMessage{}, completing: map[string]completion{}, signings: map[string]*signing{}, hovers: map[string]string{}, asks: map[string]bool{}, parsing: map[string]bool{}, pendingParse: map[string]int{}, parseStates: map[string]string{}, set: make(chan struct{}), done: make(chan struct{})}
	r.init = rewrite(first, o.inactive)
	r.refreshes = refreshes(first)
	r.gen = 1
	if o.install != nil {
		r.install(first)
	} else {
		if m := parse(first); m.ID != nil {
			r.pending[key(m.ID)] = m.ID
		}
		c, err := r.start(1)
		if err != nil {
			_ = refuse(out, first, fmt.Sprintf("Cannot start clangd: %v", err))
			return err
		}
		r.clangd, r.ready = c, true
		if err := c.to.Write(r.init); err != nil {
			return err
		}
	}
	if o.prepare != nil {
		go func() {
			if !o.prepare() {
				return
			}
			// Not before the editor is set up: a restart fails what clangd
			// owes, and a failed initialize is a server the editor never
			// asks again. A small folder's database is written before
			// clangd has answered it.
			select {
			case <-r.set:
			case <-r.done:
				return
			}
			r.mu.Lock()
			// An install still under way starts clangd on the database.
			again := !r.installing && !r.dead && !r.closed
			r.mu.Unlock()
			if again {
				fmt.Fprintln(r.o.log, "clangd: the compilation database is written; starting clangd on it")
				r.restart()
			}
		}()
	}
	go func() {
		for {
			body, err := frame.Read(in)
			if err != nil {
				break
			}
			r.fromEditor(body)
		}
		r.finish()
	}()
	<-r.done
	// clangd ends before c-host does: it is given a moment to finish what
	// it writes (its index), then killed, never left running on its own.
	r.mu.Lock()
	c := r.clangd
	r.mu.Unlock()
	if c != nil {
		kill(c, 2*time.Second)
		<-c.exited
	}
	return nil
}

// start runs clangd of generation gen, and reads what it says.
func (r *relay) start(gen int) (*clangd, error) {
	cmd, err := r.o.launch()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = r.o.log
	hide(cmd)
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
	c := &clangd{cmd: cmd, to: frame.NewWriter(stdin), in: stdin, gen: gen, exited: make(chan struct{})}
	go func() {
		br := bufio.NewReaderSize(stdout, 64<<10)
		for {
			body, err := frame.Read(br)
			if err != nil {
				break
			}
			r.fromClangd(c, body)
		}
		_ = cmd.Wait()
		close(c.exited)
		r.ended(c)
	}()
	return c, nil
}

// fromEditor routes one message of the editor's.
func (r *relay) fromEditor(body []byte) {
	m := parse(body)
	if m.Method == RestartMethod && m.ID != nil {
		r.mu.Lock()
		installing := r.installing
		r.mu.Unlock()
		if !installing { // the install starts it when it is done
			r.restart()
		}
		r.answer(m.ID, nil)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case m.Method == "" && m.ID != nil: // an answer to clangd
		if r.asks[key(m.ID)] {
			delete(r.asks, key(m.ID))
			r.send(body)
		}
		return // an answer to a clangd before a restart: dropped
	case m.ID != nil: // a request
		if r.dead {
			r.fail(m.ID, requestFailed, "clangd stopped: reload the window to start it again")
			return
		}
		if r.installing {
			if m.Method == "shutdown" {
				r.shutdown = true
				r.answer(m.ID, nil)
			} else {
				r.fail(m.ID, contentModified, "clangd is being installed")
			}
			return
		}
		if m.Method == "shutdown" {
			r.shutdown = true
		}
		var line, after string
		if m.Method == "textDocument/completion" {
			var c bool
			line, after, c = r.docs.lineAround(m.Params)
			if inLiteral(line, c) || inDirectiveText(line) {
				r.answer(m.ID, map[string]any{"isIncomplete": false, "items": []any{}})
				return
			}
		}
		r.pending[key(m.ID)] = m.ID
		if m.Method == "textDocument/completion" {
			c := completion{word: typedWord(line)}
			if after != "" {
				c.next = after[0]
			}
			if n := completionLimit(c.word); n > 0 && !r.o.userLimit {
				body, c.keep = withLimit(body, n), editorLimit
			}
			r.completing[key(m.ID)] = c
		}
		if m.Method == "textDocument/signatureHelp" {
			r.askCallee(m)
		}
	default: // a notification
		if m.Method == "textDocument/didClose" {
			r.endParse(uriOf(m.Params))
		}
		if r.docs.track(m.Method, m.Params) && !r.ready {
			return // the replay after the restart sends the documents as they are
		}
		if m.Method == "initialized" {
			if r.inited == nil {
				close(r.set)
			}
			r.inited = body
			if !r.ready {
				return // the replay sends it
			}
		}
		if m.Method == "exit" {
			r.shutdown = true
			go r.reap(r.clangd)
		}
	}
	if !r.ready {
		r.queue = append(r.queue, body)
		return
	}
	r.send(body)
}

// post sends to clangd, or holds for it until it is initialized; the lock
// is held.
func (r *relay) post(body []byte) {
	if !r.ready {
		r.queue = append(r.queue, body)
		return
	}
	r.send(body)
}

// askCallee asks clangd's hover about the name of the call a signature
// help request m is in, when there is one (see macrosig.go); the lock is
// held.
func (r *relay) askCallee(m message) {
	uri, c, ok := r.docs.callAt(m.Params)
	if !ok {
		return
	}
	r.own++
	id := json.RawMessage(strconv.Quote("bmeditor-hover-" + strconv.Itoa(r.own)))
	hover, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "textDocument/hover",
		"params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": c.at}})
	if err != nil {
		return
	}
	r.signings[key(m.ID)] = &signing{editor: m.ID, name: c.name, active: c.active}
	r.hovers[key(id)] = key(m.ID)
	r.post(hover)
}

// hovered takes clangd's hover about the callee of the signature help sig,
// and sends clangd's answer to it if that came first; the lock is held.
func (r *relay) hovered(sig string, body []byte) {
	s, ok := r.signings[sig]
	if !ok {
		return
	}
	s.hovered = true
	s.macro, _ = macroSignature(body, s.name, s.active)
	if s.held == nil {
		return
	}
	delete(r.signings, sig)
	delete(r.pending, sig)
	_ = r.out.Write(s.answer(s.held))
}

// send writes to the current clangd; the lock is held.
func (r *relay) send(body []byte) {
	if r.clangd != nil {
		_ = r.clangd.to.Write(body)
	}
}

// fromClangd routes one message of c's.
func (r *relay) fromClangd(c *clangd, body []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.gen != r.gen {
		return // a clangd before a restart
	}
	m := parse(body)
	switch {
	case m.Method == "" && m.ID != nil:
		if c.gen > 1 && key(m.ID) == key(restartID(c.gen)) {
			r.replay()
			return
		}
		if sig, ok := r.hovers[key(m.ID)]; ok {
			delete(r.hovers, key(m.ID))
			r.hovered(sig, body)
			return
		}
		if s, ok := r.signings[key(m.ID)]; ok {
			if !s.hovered {
				s.held = body // pending still: a restart fails it
				return
			}
			delete(r.signings, key(m.ID))
			body = s.answer(body)
		}
		delete(r.pending, key(m.ID))
		if c, ok := r.completing[key(m.ID)]; ok {
			delete(r.completing, key(m.ID))
			body = tidyCompletion(body, c)
		}
	case m.ID != nil:
		r.asks[key(m.ID)] = true
	case m.Method == "window/logMessage":
		var p struct {
			Type    int    `json:"type"`
			Message string `json:"message"`
		}
		if json.Unmarshal(m.Params, &p) == nil && p.Type == 1 {
			fmt.Fprintln(r.o.log, "clangd:", p.Message)
		}
	case m.Method == "textDocument/publishDiagnostics":
		_ = r.out.Write(body)
		r.parsed(m.Params)
		return
	case m.Method == "$/progress" && r.indexProgress(m.Params):
		return
	case m.Method == "textDocument/clangd.fileStatus":
		r.fileStatus(m.Params) // clangd's own: the editor knows only progress
		return
	}
	_ = r.out.Write(body)
}

const (
	indexToken   = "backgroundIndexProgress" // clangd's
	indexLoading = "Loading index…"
	indexing     = "indexing"
)

// indexProgress shows the progress of clangd's background index, and
// answers whether params were that. clangd counts reading the whole stored
// index as one task, so in a big project it said "indexing: 0/1" for
// minutes with nothing being indexed: that shows as loading, and the
// counts only once there are more. The lock is held.
func (r *relay) indexProgress(params json.RawMessage) bool {
	var p struct {
		Token json.RawMessage `json:"token"`
		Value struct {
			Kind       string   `json:"kind"`
			Message    string   `json:"message"` // "12/340"
			Percentage *float64 `json:"percentage"`
		} `json:"value"`
	}
	if json.Unmarshal(params, &p) != nil || string(p.Token) != strconv.Quote(indexToken) {
		return false
	}
	switch p.Value.Kind {
	case "begin":
		if r.o.shows("index") {
			r.beginIndex(indexLoading)
		}
	case "report":
		var done, total int
		if _, err := fmt.Sscanf(p.Value.Message, "%d/%d", &done, &total); err != nil || r.index == "" || total <= 1 && done == 0 {
			break
		}
		if r.index != indexing {
			r.beginIndex(indexing)
		}
		value := map[string]any{"kind": "report", "message": p.Value.Message}
		if p.Value.Percentage != nil {
			value["percentage"] = *p.Value.Percentage
		}
		r.work(indexToken, value)
	case "end":
		r.endIndex()
	}
	return true
}

// beginIndex shows the index's progress under title: a title changes only
// with a new begin. The lock is held.
func (r *relay) beginIndex(title string) {
	r.endIndex()
	r.index = title
	r.work(indexToken, map[string]any{"kind": "begin", "title": title, "cancellable": false})
}

func (r *relay) endIndex() {
	if r.index != "" {
		r.index = ""
		r.work(indexToken, map[string]any{"kind": "end"})
	}
}

// fileStatus shows the parse of a document the editor has open as progress
// in the status bar: in a big project (Unreal's) clangd takes minutes over
// a file's includes, with no colours or completion meanwhile, and its
// background index's progress said nothing of it. What clangd runs on a
// parsed file (a hover, its colours) is not shown, or the bar would flicker
// with every request. Nor is a parse shorter than parseAfter: clangd parses
// the file again after every key, and the bar spun with each. The lock is
// held.
func (r *relay) fileStatus(params json.RawMessage) {
	var p struct {
		URI   string `json:"uri"`
		State string `json:"state"` // "parsing includes, running Hover", "idle"
	}
	if json.Unmarshal(params, &p) != nil {
		return
	}
	if _, open := r.docs[p.URI]; !open || !strings.Contains(p.State, "parsing") {
		r.endParse(p.URI)
		return
	}
	if r.parsing[p.URI] {
		if r.parseStates[p.URI] != p.State {
			r.parseStates[p.URI] = p.State
			r.parseProgress(p.URI, map[string]any{"kind": "report", "message": p.State})
		}
		return
	}
	r.parseStates[p.URI] = p.State
	if r.o.parseAfter <= 0 {
		r.showParse(p.URI)
		return
	}
	if _, waiting := r.pendingParse[p.URI]; waiting {
		return
	}
	r.parseTurn++
	turn, uri := r.parseTurn, p.URI
	r.pendingParse[uri] = turn
	time.AfterFunc(r.o.parseAfter, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.pendingParse[uri] != turn || r.closed {
			return // it ended meanwhile
		}
		delete(r.pendingParse, uri)
		r.showParse(uri)
	})
}

// showParse begins the progress of a document's parse; the lock is held.
func (r *relay) showParse(uri string) {
	if !r.o.shows("file") {
		return
	}
	r.parsing[uri] = true
	r.parseProgress(uri, map[string]any{"kind": "begin", "title": fileName(uri), "message": r.parseStates[uri], "cancellable": false})
}

// endParse ends the progress of a document's parse, if it shows; the lock
// is held.
func (r *relay) endParse(uri string) {
	delete(r.pendingParse, uri)
	delete(r.parseStates, uri)
	if !r.parsing[uri] {
		return
	}
	delete(r.parsing, uri)
	r.parseProgress(uri, map[string]any{"kind": "end"})
}

// endWork ends every parse and the index's progress shown: the clangd at
// work has gone.
func (r *relay) endWork() {
	r.endIndex()
	for uri := range r.parsing {
		r.endParse(uri)
	}
	clear(r.pendingParse)
	clear(r.parseStates)
}

func (r *relay) parseProgress(uri string, value map[string]any) {
	r.work("bmeditor-clangd-parse "+uri, value)
}

func (r *relay) work(token string, value map[string]any) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "$/progress", "params": map[string]any{"token": token, "value": value}})
	_ = r.out.Write(body)
}

func uriOf(params json.RawMessage) string {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
	}
	_ = json.Unmarshal(params, &p)
	return p.TextDocument.URI
}

// fileName is the last part of a file URI, as the status bar names it.
func fileName(uri string) string {
	if u, err := url.Parse(uri); err == nil && u.Path != "" {
		return path.Base(u.Path)
	}
	return path.Base(uri)
}

// parsed follows a document's first diagnostics: clangd has parsed it.
// The editor asked for its semantic tokens on opening it, and in a big
// project (Unreal's) clangd answers that only once the parse is done,
// long after the editor stopped waiting, so the code kept the grammar's
// colours alone. It is told to ask again, once per opening; the lock is
// held.
func (r *relay) parsed(params json.RawMessage) {
	var p struct {
		URI string `json:"uri"`
	}
	if !r.refreshes || json.Unmarshal(params, &p) != nil {
		return
	}
	d, ok := r.docs[p.URI]
	if !ok || d.parsed {
		return
	}
	d.parsed = true
	r.refreshed++
	// The editor's answer has an id clangd never sent, so it is dropped.
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "bmeditor-tokens-" + strconv.Itoa(r.refreshed), "method": "workspace/semanticTokens/refresh"})
	_ = r.out.Write(body)
}

// replay opens the editor's documents in a restarted clangd, then sends
// what the editor sent meanwhile; the lock is held.
func (r *relay) replay() {
	if r.inited != nil {
		r.send(r.inited)
	} else {
		r.send([]byte(`{"jsonrpc":"2.0","method":"initialized","params":{}}`))
	}
	for uri, d := range r.docs {
		open, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "textDocument/didOpen", "params": map[string]any{
			"textDocument": map[string]any{"uri": uri, "languageId": d.Language, "version": d.Version, "text": d.Text},
		}})
		r.send(open)
	}
	for _, body := range r.queue {
		r.send(body)
	}
	r.queue, r.ready = nil, true
}

func restartID(gen int) json.RawMessage {
	return json.RawMessage(strconv.Quote("bmeditor-restart-" + strconv.Itoa(gen)))
}

// restart replaces clangd with a new one: the requests the old one owed
// are answered with an error, so none is left waiting.
func (r *relay) restart() {
	r.mu.Lock()
	old := r.clangd
	for _, id := range r.pending {
		r.fail(id, contentModified, "clangd restarted")
	}
	r.pending, r.completing, r.asks, r.queue = map[string]json.RawMessage{}, map[string]completion{}, map[string]bool{}, nil
	r.signings, r.hovers = map[string]*signing{}, map[string]string{}
	r.endWork() // the new clangd says again what it parses
	for _, d := range r.docs {
		d.parsed = false // the new clangd parses them again
	}
	r.gen++
	gen := r.gen
	r.ready, r.clangd, r.dead = false, nil, false
	r.mu.Unlock()
	if old != nil {
		_ = old.in.Close()
		_ = old.cmd.Process.Kill()
	}
	c, err := r.start(gen)
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.gen || r.closed {
		if c != nil {
			_ = c.in.Close()
			_ = c.cmd.Process.Kill() // restarted again meanwhile, or the editor has gone
		}
		return
	}
	if err != nil {
		fmt.Fprintln(r.o.log, "clangd: restart:", err)
		r.die("clangd could not start again: " + err.Error())
		return
	}
	r.clangd = c
	init := map[string]json.RawMessage{}
	_ = json.Unmarshal(r.init, &init)
	init["id"] = restartID(gen)
	body, _ := json.Marshal(init)
	_ = c.to.Write(body)
}

// ended is c's exit: the end after the editor's exit, else a crash, which
// starts clangd again unless it keeps crashing.
func (r *relay) ended(c *clangd) {
	r.mu.Lock()
	if c.gen != r.gen {
		r.mu.Unlock()
		return
	}
	if r.shutdown {
		r.mu.Unlock()
		r.finish()
		return
	}
	how := c.cmd.ProcessState.String() // exit status 3, signal: killed
	if r.inited == nil {
		fmt.Fprintln(r.o.log, "clangd: it stopped while starting ("+how+")")
		// It stopped before the editor was set up: starting it again would
		// stop it again.
		r.die("clangd stopped while starting; see Output for why.")
		r.mu.Unlock()
		return
	}
	now := time.Now()
	recent := r.crashes[:0]
	for _, t := range r.crashes {
		if now.Sub(t) < crashWindow {
			recent = append(recent, t)
		}
	}
	r.crashes = append(recent, now)
	if len(r.crashes) > crashLimit {
		fmt.Fprintln(r.o.log, "clangd: it stopped ("+how+"); not starting it again")
		r.die("clangd stopped " + strconv.Itoa(len(r.crashes)) + " times in a few minutes; see Output for why. Reload the window to start it again.")
		r.mu.Unlock()
		return
	}
	r.mu.Unlock()
	fmt.Fprintln(r.o.log, "clangd: it stopped ("+how+"); starting it again")
	r.restart()
}

// die gives up on clangd: what it owed fails, the editor is told; the lock
// is held.
func (r *relay) die(why string) {
	r.dead, r.ready = true, true
	for _, id := range r.pending {
		r.fail(id, requestFailed, why)
	}
	r.pending, r.completing, r.queue = map[string]json.RawMessage{}, map[string]completion{}, nil
	r.signings, r.hovers = map[string]*signing{}, map[string]string{}
	r.endWork()
	show, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "window/showMessage", "params": map[string]any{"type": 1, "message": why}})
	_ = r.out.Write(show)
}

// reap kills a clangd that has not exited soon after the editor's exit.
func (r *relay) reap(c *clangd) {
	if c == nil {
		r.finish()
		return
	}
	kill(c, 2*time.Second)
}

// kill kills c unless it ends within grace.
func kill(c *clangd, grace time.Duration) {
	select {
	case <-c.exited:
	case <-time.After(grace):
		_ = c.cmd.Process.Kill()
	}
}

// finish ends serve: the editor has gone, or clangd exited after its exit.
func (r *relay) finish() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return
	}
	r.closed, r.shutdown = true, true
	if c := r.clangd; c != nil {
		_ = c.in.Close() // serve waits for it to end
	}
	close(r.done)
}

func (r *relay) answer(id json.RawMessage, result any) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	_ = r.out.Write(body)
}

func (r *relay) fail(id json.RawMessage, code int, msg string) {
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{"code": code, "message": msg}})
	_ = r.out.Write(body)
}

// rewrite adds what the editor's initialize does not ask for itself, of
// clangd's extensions to the protocol: each file's status (fileStatus shows
// it) and, when asked, the inactive regions.
func rewrite(body []byte, inactive bool) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return body
	}
	params := object(m, "params")
	object(params, "initializationOptions")["clangdFileStatus"] = true
	if inactive {
		td := object(object(params, "capabilities"), "textDocument")
		td["inactiveRegionsCapabilities"] = map[string]any{"inactiveRegions": true}
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

func object(m map[string]any, name string) map[string]any {
	if o, ok := m[name].(map[string]any); ok {
		return o
	}
	o := map[string]any{}
	m[name] = o
	return o
}

// refuse answers the first request with an error the editor shows.
func refuse(out *frame.Writer, first []byte, message string) error {
	m := parse(first)
	if m.ID == nil {
		return nil
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32002, "message": message}})
	return out.Write(body)
}

// refreshes is whether the editor's initialize says it asks for semantic
// tokens again on workspace/semanticTokens/refresh.
func refreshes(initialize []byte) bool {
	var m struct {
		Params struct {
			Capabilities struct {
				Workspace struct {
					SemanticTokens struct {
						RefreshSupport bool `json:"refreshSupport"`
					} `json:"semanticTokens"`
				} `json:"workspace"`
			} `json:"capabilities"`
		} `json:"params"`
	}
	return json.Unmarshal(initialize, &m) == nil && m.Params.Capabilities.Workspace.SemanticTokens.RefreshSupport
}
