package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"bmeditor-python/bmext/host"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/prof"
	"bmeditor-python/internal/pytests"
	"bmeditor-python/internal/runconf"
)

// Programs run one at a time, and the frontend follows them:
//
//	py/started {what, title, command}   what is run, tests or profile
//	py/output  {stream, text}           as written, not by the line
//	py/test    pytests.Event
//	py/profile prof.Profile
//	py/exit    {what, code, error}      the end

const (
	whatRun     = "run"
	whatTests   = "tests"
	whatCollect = "collect"
	whatProfile = "profile"
)

func (st *state) output(stream, text string) {
	st.notify("py/output", map[string]string{"stream": stream, "text": text})
}

// launch starts c; after runs once it has ended, before py/exit.
func (st *state) launch(what, title string, c proc.Command, after func()) error {
	if r := st.programs.Running(); r != "" {
		return &host.Error{Code: "RUNNING", Message: "Something is running already (" + r + "). Stop it first."}
	}
	st.notify("py/started", map[string]string{"what": what, "title": title, "command": commandLine(c.Argv)})
	err := st.programs.Start(c, what, st.output, func(err error) {
		if after != nil {
			after()
		}
		code, text := 0, ""
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if code = ee.ExitCode(); code < 0 {
				text = "stopped"
			}
		} else if err != nil {
			code, text = -1, err.Error()
		}
		st.notify("py/exit", map[string]any{"what": what, "code": code, "error": text})
	})
	if err != nil {
		st.notify("py/exit", map[string]any{"what": what, "code": -1, "error": err.Error()})
	}
	return err
}

// target names a configuration, with the open file for Current File, or a
// file to run by itself.
// sampleRate is the profilers' samples a second: fine enough to find what is
// slow, and it hardly slows the program.
const sampleRate = 200

type target struct {
	Name string `json:"name"`
	File string `json:"file"`
	Mode string `json:"mode"` // a profile's: cpu or mem
}

func (st *state) resolve(e env, t target, p runconf.Purpose) (runconf.Launch, error) {
	if e.setup {
		return runconf.Launch{}, errSetup
	}
	if e.err != nil {
		return runconf.Launch{}, &host.Error{Code: "NEED_ENV", Message: e.err.Error()}
	}
	if t.File != "" && filepath.Ext(t.File) != ".py" && filepath.Ext(t.File) != ".pyw" {
		t.File = ""
	}
	if t.Name == "" {
		return runconf.Resolve(runconf.CurrentFile, e.root, t.File, e.py, p)
	}
	all, err := runconf.All(e.root)
	for _, c := range all {
		if c.Name == t.Name {
			return runconf.Resolve(c, e.root, t.File, e.py, p)
		}
	}
	if err != nil {
		return runconf.Launch{}, err
	}
	return runconf.Launch{}, fmt.Errorf("there is no run configuration named %s", t.Name)
}

var errSetup = &host.Error{Code: "NEED_SETUP", Message: "This uv project has no environment yet. uv sync creates .venv and installs what uv.lock and pyproject.toml name."}

type testParams struct {
	IDs []string `json:"ids"`
}

func (st *state) tests(e env, ids []string, collect bool) (runconf.Launch, error) {
	if e.setup {
		return runconf.Launch{}, errSetup
	}
	if e.err != nil {
		return runconf.Launch{}, &host.Error{Code: "NEED_ENV", Message: e.err.Error()}
	}
	fw, err := pytests.Framework(e.set.Tests, e.root, e.py)
	if err != nil {
		return runconf.Launch{}, &host.Error{Code: "NO_PYTEST", Message: err.Error()}
	}
	return pytests.Launch(st.data, fw, e.root, ids, collect, e.py)
}

func (st *state) runTests(e env, ids []string, collect bool) error {
	l, err := st.tests(e, ids, collect)
	if err != nil {
		return err
	}
	if r := st.programs.Running(); r != "" {
		return &host.Error{Code: "RUNNING", Message: "Something is running already (" + r + "). Stop it first."}
	}
	hear, err := pytests.Listen(func(ev pytests.Event) { st.notify("py/test", ev) })
	if err != nil {
		return err
	}
	what := whatTests
	if collect {
		what = whatCollect
	}
	c := l.Command()
	c.Env = append(c.Env, hear.Env)
	if err := st.launch(what, "Tests", c, hear.Wait); err != nil {
		hear.Close()
		return err
	}
	return nil
}

func (st *state) temp(name string) (string, error) {
	st.mu.Lock()
	st.seq++
	n := st.seq
	st.mu.Unlock()
	dir := filepath.Join(st.data, "profiles")
	return filepath.Join(dir, fmt.Sprintf("%d-%d-%s", os.Getpid(), n, name)), os.MkdirAll(dir, 0o755)
}

func (st *state) profile(e env, t target) error {
	if t.Mode != "cpu" && t.Mode != "mem" {
		return fmt.Errorf("no profile of kind %q", t.Mode)
	}
	l, err := st.resolve(e, t, runconf.Profile)
	if err != nil {
		return err
	}
	script, err := prof.Script(st.data)
	if err != nil {
		return err
	}
	out, err := st.temp("profile.json")
	if err != nil {
		return err
	}
	st.setProfiling(out)
	err = st.launch(whatProfile, l.Title, l.Wrapped(script, t.Mode, out, strconv.Itoa(sampleRate)), func() {
		st.setProfiling("")
		p, err := prof.Read(out)
		os.Remove(out)
		os.Remove(out + ".stop")
		if err != nil {
			st.output("stderr", err.Error()+"\n")
			return
		}
		p.Title = l.Title
		st.notify("py/profile", p)
	})
	if err != nil {
		st.setProfiling("")
	}
	return err
}

func (st *state) setProfiling(path string) {
	st.mu.Lock()
	st.profiling = path
	st.mu.Unlock()
}

// stop ends what runs. A profile is asked for first: killed, the program
// would leave none.
func (st *state) stop() {
	st.mu.Lock()
	out := st.profiling
	st.mu.Unlock()
	if out != "" && os.WriteFile(out+".stop", nil, 0o644) == nil {
		for range 60 {
			if st.programs.Running() == "" {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	st.programs.Stop(2 * time.Second)
}

type spyParams struct {
	PID     int    `json:"pid"`
	Seconds int    `json:"seconds"`
	Title   string `json:"title"`
}

func (st *state) spy(ctx context.Context, e env, p spyParams) error {
	if p.PID <= 0 || p.Seconds < 1 || p.Seconds > 600 {
		return errors.New("give a process and from 1 to 600 seconds")
	}
	bin, err := st.tools(e.set).PySpy(ctx, func(text string, _ int) { st.output("info", text+"\n") })
	if err != nil {
		return err
	}
	out, err := st.temp("spy.txt")
	if err != nil {
		return err
	}

	args := prof.SpyArgs(p.PID, p.Seconds, sampleRate, out)
	var said strings.Builder
	c := proc.Command{Argv: append([]string{bin}, args...), Dir: e.root}
	if r := st.programs.Running(); r != "" {
		return &host.Error{Code: "RUNNING", Message: "Something is running already (" + r + "). Stop it first."}
	}
	st.notify("py/started", map[string]string{"what": whatProfile, "title": p.Title, "command": commandLine(c.Argv)})
	return st.programs.Start(c, whatProfile, func(stream, text string) {
		st.mu.Lock()
		said.WriteString(text)
		st.mu.Unlock()
		st.output(stream, text)
	}, func(err error) {
		b, rerr := os.ReadFile(out)
		os.Remove(out)
		text, code := "", 0
		if rerr == nil && len(b) > 0 {
			pr := prof.FromSpy(string(b), sampleRate)
			pr.Title, pr.Seconds = p.Title, float64(p.Seconds)
			st.notify("py/profile", pr)
		} else {
			code, text = 1, "py-spy took no profile"
			if err != nil {
				text += ": " + err.Error()
			}
			st.mu.Lock()
			help := prof.SpyHelp(said.String(), commandLine(append([]string{bin}, prof.SpyArgs(p.PID, p.Seconds, sampleRate, filepath.Join(e.root, "profile.txt"))...)))
			st.mu.Unlock()
			if help != "" {
				st.output("stderr", help+"\n")
			}
		}
		st.notify("py/exit", map[string]any{"what": whatProfile, "code": code, "error": text})
	})
}

type process struct {
	PID     int    `json:"pid"`
	Command string `json:"command"`
}

// processes are the Python programs that run, without the extension's own.
func (st *state) processes(ctx context.Context) ([]process, error) {
	argv := []string{"ps", "-axww", "-o", "pid=,command="}
	if runtime.GOOS == "windows" {
		argv = []string{"powershell", "-NoProfile", "-NonInteractive", "-Command",
			`Get-CimInstance Win32_Process -Filter "Name LIKE 'python%'" | ForEach-Object { "$($_.ProcessId) $($_.CommandLine)" }`}
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	proc.Hide(cmd)
	b, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("list the processes: %w", err)
	}
	return pythons(string(b), st.data), nil
}

func pythons(list, data string) []process {
	out := []process{}
	for l := range strings.Lines(list) {
		id, command, _ := strings.Cut(strings.TrimSpace(l), " ")
		pid, err := strconv.Atoi(id)
		command = strings.TrimSpace(command)
		if err != nil || command == "" || strings.Contains(command, filepath.Join(data, "servers-")) || strings.Contains(command, "debugpy.adapter") {
			continue
		}
		program, _, _ := strings.Cut(strings.TrimPrefix(command, `"`), " ")
		if name := strings.ToLower(program[strings.LastIndexAny(program, `/\`)+1:]); strings.HasPrefix(name, "python") {
			out = append(out, process{pid, command})
		}
	}
	return out
}

func (st *state) registerPrograms() {
	handle(st, "run", func(_ context.Context, e env, t target) (any, error) {
		l, err := st.resolve(e, t, runconf.Run)
		if err != nil {
			return nil, err
		}
		return nil, st.launch(whatRun, l.Title, l.Command(), nil)
	})
	handle(st, "debugLaunch", func(_ context.Context, e env, t target) (any, error) {
		l, err := st.resolve(e, t, runconf.Debug)
		if err != nil {
			return nil, err
		}
		return debugLaunch(l, e.set.JustMyCode), nil
	})
	handle(st, "profile", func(_ context.Context, e env, t target) (any, error) { return nil, st.profile(e, t) })
	handle(st, "profileProcess", func(ctx context.Context, e env, p spyParams) (any, error) { return nil, st.spy(ctx, e, p) })
	handle(st, "openProfile", func(_ context.Context, e env, p struct{ File string }) (any, error) {
		b, err := os.ReadFile(p.File)
		if err != nil {
			return nil, err
		}
		pr := prof.FromSpy(string(b), 100)
		if pr.Samples == 0 {
			return nil, errors.New("that is no py-spy recording in the raw format")
		}
		pr.Title = filepath.Base(p.File)
		return pr, nil
	})
	handle(st, "processes", func(ctx context.Context, _ env, _ none) (any, error) { return st.processes(ctx) })

	handle(st, "collectTests", func(_ context.Context, e env, _ none) (any, error) { return nil, st.runTests(e, nil, true) })
	handle(st, "runTests", func(_ context.Context, e env, p testParams) (any, error) { return nil, st.runTests(e, p.IDs, false) })
	handle(st, "debugTests", func(_ context.Context, e env, p testParams) (any, error) {
		l, err := st.tests(e, p.IDs, false)
		if err != nil {
			return nil, err
		}
		hear, err := pytests.Listen(func(ev pytests.Event) { st.notify("py/test", ev) })
		if err != nil {
			return nil, err
		}
		st.mu.Lock()
		if st.listener != nil {
			st.listener.Close()
		}
		st.listener = hear
		st.mu.Unlock()
		l.Env = append(l.Env, hear.Env)
		return debugLaunch(l, e.set.JustMyCode), nil
	})

	st.s.Handle("input", func(_ context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			Text string `json:"text"`
			End  bool   `json:"end"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		return nil, st.programs.Input(p.Text, p.End)
	})
	st.s.Handle("stop", func(context.Context, json.RawMessage) (any, error) { st.stop(); return nil, nil })
}

func debugLaunch(l runconf.Launch, justMyCode bool) map[string]any {
	return map[string]any{"adapter": "debugpy", "title": l.Title, "args": l.DebugArgs(justMyCode)}
}
