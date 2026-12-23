// Command python-host is the Python extension's backend. The editor starts
// it as the backend, and the frontend calls its methods with api.call; with
// the argument lsp it is the language server instead (basedpyright and
// Ruff), and with dap the debugger (debugpy).
//
// The backend knows the project's interpreter, packages and run
// configurations. It runs two things at a time at most: a program (run,
// tests, profile) and a job on the environment (an install).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"bmeditor-python/bmext/host"
	"bmeditor-python/internal/dap"
	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/lsp"
	"bmeditor-python/internal/pkgs"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/pytests"
	"bmeditor-python/internal/reqs"
	"bmeditor-python/internal/runconf"
	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/tools"
)

func main() {
	if len(os.Args) > 1 {
		run, ok := map[string]func() error{"lsp": lsp.Run, "dap": dap.Run}[os.Args[1]]
		if !ok {
			fmt.Fprintln(os.Stderr, "python-host: no mode", os.Args[1])
			os.Exit(2)
		}
		if err := run(); err != nil {
			fmt.Fprintf(os.Stderr, "python-host %s: %v\n", os.Args[1], err)
			os.Exit(1)
		}
		return
	}
	data, err := settings.Data()
	if err == nil {
		err = os.MkdirAll(data, 0o755)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "python-host:", err)
		os.Exit(1)
	}
	s := host.New()
	st := &state{data: data, s: s, notify: func(m string, v any) { _ = s.Notify(m, v) }}
	st.register()
	err = s.Serve(context.Background(), os.Stdin, os.Stdout)
	// A program must not outlive the editor that shows it.
	st.programs.Stop(0)
	st.stopJob()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

type state struct {
	data   string
	s      *host.Server
	notify func(method string, v any)

	programs  proc.Runner
	profiling string // the profile being taken's file, for Stop

	mu        sync.Mutex
	job       string // the job on the environment that runs
	cancelJob context.CancelFunc
	listener  *pytests.Listener // of the tests being debugged
	seq       int
}

// picks are the user's choices in a project, kept in the data folder: they
// are this machine's, not the project's.
type picks struct {
	Interpreter string `json:"interpreter"`
	Selected    string `json:"selected"` // a configuration's name
	Level       string `json:"level"`    // of warnings, "" for the setting's
}

func (st *state) picksPath(root string) string {
	return filepath.Join(settings.Folder(st.data, root), "picks.json")
}

func (st *state) picks(root string) picks {
	var p picks
	_ = settings.ReadJSON(st.picksPath(root), &p)
	return p
}

func (st *state) pick(root string, change func(*picks)) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	p := st.picks(root)
	change(&p)
	return settings.WriteJSON(st.picksPath(root), p)
}

func (st *state) root() (string, error) {
	c := st.s.Context()
	r := c.Folder
	if r == "" {
		r = c.Project.Dir
	}
	if r == "" {
		return "", &host.Error{Code: "NO_FOLDER", Message: "Open a folder first."}
	}
	return filepath.Abs(r)
}

// settings are the project's over the global ones, with what is picked in
// the panel over both.
func (st *state) settings(root string) settings.Settings {
	c := st.s.Context()
	values := map[string]string{}
	maps.Copy(values, c.Settings)
	for k, v := range c.Project.Settings {
		if v != "" {
			values[k] = v
		}
	}
	s := settings.From(values, root)
	p := st.picks(root)
	if p.Level != "" {
		s.TypeChecking, s.LevelPicked = p.Level, true
	}
	if p.Interpreter != "" {
		if _, err := os.Stat(p.Interpreter); err == nil {
			s.Interpreter = p.Interpreter
		}
	}
	return s
}

func (st *state) tools(s settings.Settings) tools.Tools {
	return tools.Tools{Data: st.data, UVPath: s.UVPath}
}

// env is the open project as a call needs it.
type env struct {
	root string
	set  settings.Settings
	py   interp.Interpreter
	err  error // why there is no interpreter
	man  pkgs.Manager
	// setup says that a uv project has no environment of its own yet: uv
	// sync makes it.
	setup bool
}

func (st *state) env(ctx context.Context) (env, error) {
	root, err := st.root()
	if err != nil {
		return env{}, err
	}
	e := env{root: root, set: st.settings(root)}
	e.py, e.err = interp.Pick(ctx, root, e.set.Interpreter)
	e.man = pkgs.Choose(root, e.set.Manager, st.tools(e.set).FindUV())
	// Another project's active environment is not this one's, and uv sync
	// would empty it of what this project does not need.
	if e.man.Kind == pkgs.UVProject && e.set.Interpreter == "" && !(e.py.Local && e.py.Venv) {
		e.setup, e.py.Venv, e.py.Conda = true, false, false
	}
	return e, nil
}

func failure(code string, err error) error {
	if err == nil {
		return nil
	}
	var h *host.Error
	if errors.As(err, &h) || errors.Is(err, context.Canceled) {
		return err
	}
	return &host.Error{Code: code, Message: err.Error()}
}

// handle registers a method that needs the open project.
func handle[T any](st *state, method string, fn func(ctx context.Context, e env, p T) (any, error)) {
	st.s.Handle(method, func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p T
		if len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &p); err != nil {
				return nil, &host.Error{Code: "BAD_PARAMS", Message: err.Error()}
			}
		}
		e, err := st.env(ctx)
		if err != nil {
			return nil, err
		}
		out, err := fn(ctx, e, p)
		return out, failure("PYTHON", err)
	})
}

type none struct{}

// project is what the frontend shows of the open folder.
type project struct {
	Root           string              `json:"root"`
	Python         bool                `json:"python"` // the folder has Python in it
	Interpreter    *interp.Interpreter `json:"interpreter"`
	Problem        string              `json:"problem,omitempty"` // why there is no interpreter
	Manager        pkgs.Kind           `json:"manager"`
	Configurations []runconf.Config    `json:"configurations"`
	ConfigProblem  string              `json:"configProblem,omitempty"`
	Selected       string              `json:"selected"`
	Level          string              `json:"level"` // of warnings, as picked for the project
	Requirements   []string            `json:"requirements"`
	Missing        []string            `json:"missing"` // required and not installed
	Setup          bool                `json:"setup"`   // a uv project without its environment
	Framework      string              `json:"framework"`
	Running        string              `json:"running"`
	Job            string              `json:"job"`
	// Changed says the language server should start again: its settings or
	// the interpreter are not those it started with.
	Changed bool `json:"changed"`
}

func (st *state) project(ctx context.Context, e env) (project, error) {
	p := project{Root: e.root, Python: hasPython(e.root), Manager: e.man.Kind, Setup: e.setup, Requirements: reqs.Files(e.root), Missing: []string{}, Running: st.programs.Running()}
	st.mu.Lock()
	p.Job = st.job
	st.mu.Unlock()
	if e.err != nil {
		p.Problem = e.err.Error()
	} else {
		p.Interpreter = &e.py
		p.Framework, _ = pytests.Framework(e.set.Tests, e.root, e.py)
	}
	var err error
	if p.Configurations, err = runconf.All(e.root); err != nil {
		p.ConfigProblem = err.Error()
	}
	picked := st.picks(e.root).Selected
	p.Level = st.picks(e.root).Level
	p.Selected = p.Configurations[0].Name
	for _, c := range p.Configurations {
		if c.Name == picked {
			p.Selected = picked
		}
	}
	if want := e.requires(); e.err == nil && !e.setup && len(want) > 0 {
		if have, err := pkgs.List(ctx, e.py); err == nil {
			p.Missing = reqs.Missing(want, have)
		}
	}
	// The language server reads these from the data folder.
	old := settings.Load(st.data, e.root)
	_, statErr := os.Stat(filepath.Join(settings.Folder(st.data, e.root), "settings.json"))
	p.Changed = statErr == nil && !same(old, e.set)
	if p.Changed || errors.Is(statErr, fs.ErrNotExist) {
		if err := settings.Save(st.data, e.root, e.set); err != nil {
			return p, err
		}
	}
	return p, nil
}

// requires is what the project says it needs: pyproject.toml in a uv
// project, else requirements.txt, or the first file like it.
func (e env) requires() []reqs.Requirement {
	files := reqs.Files(e.root)
	if e.man.Kind == pkgs.UVProject || len(files) == 0 {
		return reqs.Project(e.root)
	}
	main := files[0]
	if slices.Contains(files, "requirements.txt") {
		main = "requirements.txt"
	}
	want, _ := reqs.Read(filepath.Join(e.root, main))
	return want
}

// changed tells every window of the editor that shows the project that it
// is not as it was; environment says the interpreter is another.
func (st *state) changed(environment bool) {
	st.notify("py/changed", map[string]bool{"environment": environment})
}

func same(a, b settings.Settings) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// hasPython looks for a Python project's files, or a .py file at the top
// or one folder down.
func hasPython(root string) bool {
	for _, n := range []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "uv.lock", "Pipfile"} {
		if _, err := os.Stat(filepath.Join(root, n)); err == nil {
			return true
		}
	}
	entries, _ := os.ReadDir(root)
	for _, en := range entries {
		if strings.HasSuffix(en.Name(), ".py") {
			return true
		}
		if en.IsDir() && !strings.HasPrefix(en.Name(), ".") && en.Name() != "node_modules" {
			if m, _ := filepath.Glob(filepath.Join(root, en.Name(), "*.py")); len(m) > 0 {
				return true
			}
		}
	}
	return false
}

func (st *state) register() {
	handle(st, "project", func(ctx context.Context, e env, _ none) (any, error) { return st.project(ctx, e) })
	handle(st, "select", func(ctx context.Context, e env, p struct{ Name string }) (any, error) {
		if err := st.pick(e.root, func(k *picks) { k.Selected = p.Name }); err != nil {
			return nil, err
		}
		st.changed(false)
		return nil, nil
	})
	handle(st, "saveConfigurations", func(ctx context.Context, e env, p struct{ Configurations []runconf.Config }) (any, error) {
		if err := runconf.Save(e.root, p.Configurations); err != nil {
			return nil, err
		}
		st.changed(false)
		return st.project(ctx, e)
	})
	// The panel's own window and the main one talk through here: a
	// notification reaches both (frontend/remote.ts).
	for method, note := range map[string]string{"ui.do": "py/do", "ui.did": "py/did", "ui.tell": "py/told"} {
		st.s.Handle(method, func(_ context.Context, raw json.RawMessage) (any, error) {
			st.notify(note, raw)
			return nil, nil
		})
	}
	st.registerEnvironments()
	st.registerPrograms()
}
