package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bmeditor-python/bmext/host"
	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/pkgs"
	"bmeditor-python/internal/prof"
	"bmeditor-python/internal/testkit"
)

// session is a backend with a project open, as the editor runs it.
type session struct {
	t    *testing.T
	c    *host.Client
	root string
	data string

	mu    sync.Mutex
	text  string
	notes chan note
}

type note struct {
	method string
	params json.RawMessage
}

func begin(t *testing.T, root, data string, set map[string]string) *session {
	t.Helper()
	er, hw := io.Pipe()
	hr, ew := io.Pipe()
	s := &session{t: t, root: root, data: data, notes: make(chan note, 10000)}
	srv := host.New()
	st := &state{data: data, s: srv, notify: func(m string, v any) { _ = srv.Notify(m, v) }}
	st.register()
	go func() { _ = srv.Serve(context.Background(), hr, hw) }()
	s.c = host.NewClient(er, ew, func(m string, p json.RawMessage) {
		if strings.HasSuffix(m, "output") {
			var o struct{ Text string }
			_ = json.Unmarshal(p, &o)
			s.mu.Lock()
			s.text += o.Text
			s.mu.Unlock()
			return
		}
		s.notes <- note{m, p}
	})
	t.Cleanup(func() { st.programs.Stop(0); st.stopJob(); ew.Close() })
	s.call("initialize", host.Context{Folder: root, Settings: set}, nil)
	return s
}

func (s *session) try(method string, params any) (json.RawMessage, error) {
	return s.c.Call(testkit.Context(s.t), method, params)
}

func (s *session) call(method string, params, into any) {
	s.t.Helper()
	b, err := s.try(method, params)
	if err != nil {
		s.t.Fatalf("%s: %v\n%s", method, err, s.said())
	}
	if into != nil {
		if err := json.Unmarshal(b, into); err != nil {
			s.t.Fatal(err)
		}
	}
}

func (s *session) said() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.text
}

func (s *session) wait(method string) json.RawMessage {
	s.t.Helper()
	end := time.After(50 * time.Second)
	for {
		select {
		case n := <-s.notes:
			if n.method == method {
				return n.params
			}
		case <-end:
			s.t.Fatalf("no %s\n%s", method, s.said())
		}
	}
}

func (s *session) job(method string, params any) {
	s.t.Helper()
	s.call(method, params, nil)
	var e struct{ Error string }
	_ = json.Unmarshal(s.wait("py/job-end"), &e)
	if e.Error != "" {
		s.t.Fatalf("%s: %s\n%s", method, e.Error, s.said())
	}
}

func (s *session) packages() map[string]string {
	var list []pkgs.Package
	s.call("packages", nil, &list)
	out := map[string]string{}
	for _, p := range list {
		out[pkgs.Normal(p.Name)] = p.Version
	}
	return out
}

func code(err error) string {
	if e, ok := err.(*host.Error); ok {
		return e.Code
	}
	return ""
}

// The whole of requirements.txt: refused outside an environment, then an
// environment, install, freeze, from the imports, upgrade, uninstall.
func requirements(t *testing.T, manager string) {
	t.Parallel()
	testkit.Tools(t)
	root := t.TempDir()
	testkit.Write(t, root, map[string]string{
		"requirements.txt": "# web\nidna==3.6\nsix\n",
		"app.py":           "import os\nimport idna\nimport app2\nimport nobody_knows_this\n", "app2.py": "",
	})
	s := begin(t, root, t.TempDir(), map[string]string{"manager": manager})
	if _, err := s.try("install", map[string]any{"names": []string{"six"}}); code(err) != "NEED_ENV" {
		t.Fatalf("installing into the system's Python: %v", err)
	}
	s.job("createEnvironment", map[string]any{"name": ".venv"})
	var p project
	s.call("project", nil, &p)
	if p.Interpreter == nil || !p.Interpreter.Local || !p.Interpreter.Venv || string(p.Manager) != map[string]string{"uv": "uv pip", "pip": "pip"}[manager] {
		t.Fatalf("project %+v", p)
	}
	if len(p.Missing) != 2 {
		t.Errorf("missing %v", p.Missing)
	}
	s.job("installRequirements", map[string]any{"file": "requirements.txt"})
	if have := s.packages(); have["idna"] != "3.6" || have["six"] == "" {
		t.Errorf("installed %v", have)
	}
	// Another window shows the project too: it is told of a change.
	s.call("setInterpreter", map[string]string{"path": p.Interpreter.Path}, nil)
	if e := string(s.wait("py/changed")); !strings.Contains(e, `"environment":true`) {
		t.Errorf("told %s", e)
	}
	s.call("setLevel", map[string]string{"level": "off"}, nil)
	s.call("project", nil, &p)
	if p.Level != "off" || !p.Changed {
		t.Errorf("level %q, changed %v", p.Level, p.Changed)
	}
	s.call("ui.tell", map[string]string{"view": "run"}, nil)
	if e := string(s.wait("py/told")); !strings.Contains(e, "run") {
		t.Errorf("told %s", e)
	}
	s.call("project", nil, &p)
	if len(p.Missing) != 0 {
		t.Errorf("still missing %v", p.Missing)
	}
	var r struct {
		Text    string
		Unknown []string
	}
	s.call("requirements", map[string]string{"from": "imports"}, &r)
	if !strings.Contains(r.Text, "idna==3.6") || strings.Contains(r.Text, "six") || strings.Contains(r.Text, "app2") || len(r.Unknown) != 1 {
		t.Errorf("from the imports: %+v", r)
	}
	s.call("requirements", map[string]string{"from": "top"}, &r)
	if !strings.Contains(r.Text, "six==") {
		t.Errorf("from the environment: %+v", r)
	}
	s.call("writeRequirements", map[string]string{"file": "requirements.new.txt", "text": r.Text}, nil)
	if _, err := s.try("writeRequirements", map[string]string{"file": "../x.txt"}); err == nil {
		t.Error("a file outside the project was written")
	}
	var old map[string]string
	s.call("outdated", nil, &old)
	if old["idna"] == "" {
		t.Errorf("outdated %v", old)
	}
	s.job("upgrade", map[string]any{"names": []string{"idna"}})
	s.job("uninstall", map[string]any{"names": []string{"six"}})
	if have := s.packages(); have["idna"] == "3.6" || have["six"] != "" {
		t.Errorf("after upgrade and uninstall %v", have)
	}
	s.call("install", map[string]any{"names": []string{"--index-url=http://x"}}, nil)
	if e := string(s.wait("py/job-end")); !strings.Contains(e, "give package names") {
		t.Errorf("an option was taken as a package: %s", e)
	}
	if _, err := s.try("deleteEnvironment", map[string]string{"prefix": root}); err == nil {
		t.Fatal("the project itself could be deleted")
	}
	s.call("deleteEnvironment", map[string]string{"prefix": filepath.Join(root, ".venv")}, nil)
	if _, err := os.Stat(filepath.Join(root, ".venv")); !os.IsNotExist(err) {
		t.Error("the environment is still there")
	}
}

func TestRequirementsWithUV(t *testing.T)  { requirements(t, "uv") }
func TestRequirementsWithPip(t *testing.T) { requirements(t, "pip") }

// The template as New Project makes it: sync, test, run with input,
// profile, stop.
func TestUVProject(t *testing.T) {
	testkit.Tools(t)
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../../templates/app")); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(root, "pyproject.toml"))
	testkit.Write(t, root, map[string]string{
		"pyproject.toml": strings.ReplaceAll(string(b), "{{name}}", "demo"),
		"spin.py":        "def spin():\n    while True: sum(range(500))\nspin()\n",
	})
	s := begin(t, root, t.TempDir(), nil)
	// Another project's environment is active: it must be left alone.
	other := testkit.Venv(t, t.TempDir(), "six")
	t.Setenv("VIRTUAL_ENV", other.Prefix)
	var p project
	s.call("project", nil, &p)
	if !p.Setup || p.Manager != pkgs.UVProject {
		t.Fatalf("before uv sync: %+v", p)
	}
	if _, err := s.try("run", target{File: filepath.Join(root, "main.py")}); code(err) != "NEED_SETUP" {
		t.Errorf("run without an environment: %v", err)
	}
	s.job("sync", nil)
	if have, err := pkgs.List(testkit.Context(t), other); err != nil || len(have) != 1 {
		t.Errorf("the other environment has %v, %v", have, err)
	}
	p = project{}
	s.call("project", nil, &p)
	if p.Setup || p.Interpreter == nil || !p.Interpreter.Local {
		t.Fatalf("after uv sync: %+v", p)
	}
	if p.Manager != pkgs.UVProject || p.Framework != "pytest" || !p.Python {
		t.Fatalf("project %+v", p)
	}
	s.job("install", map[string]any{"names": []string{"six"}})
	if b, _ := os.ReadFile(filepath.Join(root, "pyproject.toml")); !strings.Contains(string(b), "six") {
		t.Errorf("uv add did not write pyproject.toml:\n%s", b)
	}

	s.call("runTests", map[string]any{}, nil)
	passed := false
	for {
		n := <-s.notes
		if n.method == "py/test" && strings.Contains(string(n.params), `"passed"`) {
			passed = true
		}
		if n.method == "py/exit" {
			break
		}
	}
	if !passed {
		t.Errorf("no test passed\n%s", s.said())
	}

	s.call("run", target{File: filepath.Join(root, "main.py")}, nil)
	if _, err := s.try("run", target{File: filepath.Join(root, "main.py")}); code(err) != "RUNNING" {
		t.Errorf("a second program: %v", err)
	}
	s.call("input", map[string]any{"text": "Ada\n"}, nil)
	if e := string(s.wait("py/exit")); !strings.Contains(e, `"code":0`) || !strings.Contains(s.said(), "Hello, Ada!") {
		t.Errorf("exit %s\n%s", e, s.said())
	}

	s.call("profile", target{File: filepath.Join(root, "spin.py"), Mode: "cpu"}, nil)
	time.Sleep(800 * time.Millisecond)
	s.call("stop", nil, nil)
	var pr prof.Profile
	if err := json.Unmarshal(s.wait("py/profile"), &pr); err != nil || pr.Samples == 0 || !pr.Stopped {
		t.Errorf("profile %v, %d samples", err, pr.Samples)
	}
	s.wait("py/exit")

	s.call("run", target{File: filepath.Join(root, "spin.py")}, nil)
	s.call("stop", nil, nil)
	s.wait("py/exit")

	var l struct{ Args map[string]any }
	s.call("debugLaunch", target{File: filepath.Join(root, "main.py")}, &l)
	if l.Args["program"] != filepath.Join(root, "main.py") {
		t.Errorf("debug %v", l.Args)
	}
}

func TestPythons(t *testing.T) {
	got := pythons("  12 python3 app.py\n 13 /usr/bin/python3.12 -m x\n 14 vim python.txt\n 15 /d/servers-1/bin/python -m basedpyright\n 16 \"C:\\\\Py\\\\python.exe\" a.py\n", "/d")
	if len(got) != 3 || got[0].PID != 12 || got[2].PID != 16 {
		t.Errorf("%v", got)
	}
}

// The first run on a machine without uv: it is downloaded, checked, and
// makes the environment.
func TestWithoutUVOnPath(t *testing.T) {
	testkit.Tools(t)
	if i, err := interp.Pick(testkit.Context(t), t.TempDir(), ""); err != nil || i.Path == "" {
		t.Skip("no Python")
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("HOME", t.TempDir())
	root, data := t.TempDir(), t.TempDir()
	testkit.Write(t, root, map[string]string{"a.py": "print(1)\n"})
	s := begin(t, root, data, map[string]string{"manager": "uv"})
	s.job("createEnvironment", map[string]any{"name": ".venv"})
	if !strings.Contains(s.said(), data) {
		t.Errorf("uv is not the extension's own:\n%s", s.said())
	}
	s.job("install", map[string]any{"names": []string{"six"}})
	if s.packages()["six"] == "" {
		t.Error("six is not installed")
	}
}
