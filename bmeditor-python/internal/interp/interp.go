// Package interp finds the Pythons on a machine and picks the project's.
package interp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"bmeditor-python/internal/proc"
)

// Interpreter is one Python.
type Interpreter struct {
	Path    string `json:"path"`
	Version string `json:"version"` // 3.12.3
	Minor   string `json:"minor"`   // 3.12
	Prefix  string `json:"prefix"`
	Base    string `json:"base"` // the prefix of the Python a venv was made from
	Venv    bool   `json:"venv"`
	Pip     bool   `json:"pip"`
	Pytest  bool   `json:"pytest"`
	Conda   bool   `json:"conda"`
	Kind    string `json:"kind"`  // venv, conda, uv, pyenv, poetry, system
	Local   bool   `json:"local"` // inside the project
}

// Isolated says packages can be installed in it without touching a Python
// that other programs use.
func (i Interpreter) Isolated() bool { return i.Venv || i.Conda }

// Bin is the folder of the environment's programs.
func (i Interpreter) Bin() string { return filepath.Dir(i.Path) }

const probe = `import sys,json,os
from importlib.util import find_spec as f
print(json.dumps(dict(version="%d.%d.%d"%sys.version_info[:3],minor="%d.%d"%sys.version_info[:2],prefix=sys.prefix,base=sys.base_prefix,venv=sys.prefix!=sys.base_prefix,pip=f("pip") is not None,pytest=f("pytest") is not None,conda=os.path.isdir(os.path.join(sys.prefix,"conda-meta")))))`

// Probe asks a Python what it is.
func Probe(ctx context.Context, path string) (Interpreter, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-I", "-c", probe)
	proc.Hide(cmd)
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return Interpreter{}, fmt.Errorf("%s does not run: %s", path, strings.TrimSpace(string(ee.Stderr)))
		}
		return Interpreter{}, fmt.Errorf("%s does not run: %w", path, err)
	}
	i := Interpreter{Path: path}
	if err := json.Unmarshal(out, &i); err != nil {
		return i, fmt.Errorf("%s is not a Python 3: %w", path, err)
	}
	i.Kind = kind(i)
	return i, nil
}

func kind(i Interpreter) string {
	p := filepath.ToSlash(i.Prefix)
	switch {
	case i.Conda:
		return "conda"
	case i.Venv && strings.Contains(p, "pypoetry"):
		return "poetry"
	case i.Venv:
		return "venv"
	case strings.Contains(p, "/uv/python/"):
		return "uv"
	case strings.Contains(p, "/.pyenv/"):
		return "pyenv"
	}
	return "system"
}

// In is the Python of an environment's folder, "" when it has none.
func In(dir string) string {
	names := []string{"bin/python", "bin/python3"}
	if runtime.GOOS == "windows" {
		names = []string{`Scripts\python.exe`, "python.exe"}
	}
	for _, n := range names {
		if p := filepath.Join(dir, n); isFile(p) {
			return p
		}
	}
	return ""
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir() && info.Size() > 0 // Windows' Store stubs are empty
}

// localEnvs are the virtual environments in the project's folder, .venv first.
func localEnvs(root string) []string {
	var out []string
	for _, n := range []string{".venv", "venv", "env", ".env"} {
		if p := In(filepath.Join(root, n)); p != "" {
			out = append(out, p)
		}
	}
	more, _ := filepath.Glob(filepath.Join(root, "*", "pyvenv.cfg"))
	for _, m := range more {
		if p := In(filepath.Dir(m)); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

func onPath() []string {
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"python", "python3"}
	}
	for n := 15; n >= 8; n-- {
		names = append(names, fmt.Sprintf("python3.%d", n))
	}
	var out []string
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil && isFile(p) {
			if p, err = filepath.Abs(p); err == nil {
				out = append(out, p)
			}
		}
	}
	return append(out, launcher()...)
}

// launcher asks Windows' py for the Pythons installed.
func launcher() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "py", "-0p")
	proc.Hide(cmd)
	b, _ := cmd.Output()
	return pyList(string(b))
}

// pyList reads py -0p: " -V:3.12 *        C:\Python312\python.exe".
func pyList(text string) []string {
	var out []string
	for l := range strings.Lines(text) {
		if i := strings.Index(l, `:\`); i > 0 {
			out = append(out, strings.TrimSpace(l[i-1:]))
		}
	}
	return out
}

// first are the Pythons that may be the project's, best first.
func first(root string) []string {
	out := localEnvs(root)
	for _, v := range []string{"VIRTUAL_ENV", "CONDA_PREFIX"} {
		if d := os.Getenv(v); d != "" {
			if p := In(d); p != "" {
				out = append(out, p)
			}
		}
	}
	out = append(out, managed(root)...)
	return append(out, onPath()...)
}

// managed are the environments Poetry and Pipenv keep for this project
// elsewhere: named after its folder.
func managed(root string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	name := filepath.Base(root)
	var out []string
	for _, d := range []string{
		filepath.Join(home, ".cache", "pypoetry", "virtualenvs"),
		filepath.Join(home, "Library", "Caches", "pypoetry", "virtualenvs"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "pypoetry", "Cache", "virtualenvs"),
		filepath.Join(home, ".local", "share", "virtualenvs"),
		filepath.Join(home, ".virtualenvs"),
	} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			if n := e.Name(); strings.EqualFold(n, name) || len(n) > len(name) && strings.EqualFold(n[:len(name)+1], name+"-") {
				if p := In(filepath.Join(d, n)); p != "" {
					out = append(out, p)
				}
			}
		}
	}
	return out
}

// everywhere are the other Pythons of the machine: uv's, pyenv's, conda's.
func everywhere() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" {
		dataHome = filepath.Join(home, ".local", "share")
	}
	var dirs []string
	for _, g := range []string{
		filepath.Join(dataHome, "uv", "python", "*"),
		filepath.Join(os.Getenv("APPDATA"), "uv", "python", "*"),
		filepath.Join(home, ".pyenv", "versions", "*"),
		filepath.Join(home, ".pyenv", "pyenv-win", "versions", "*"),
		filepath.Join(home, "*conda3"), filepath.Join(home, "miniforge3"),
		filepath.Join(home, "*conda3", "envs", "*"), filepath.Join(home, "miniforge3", "envs", "*"),
		filepath.Join(home, "Library", "Python", "*"),
		"/opt/homebrew/opt/python@*", "/usr/local/opt/python@*",
	} {
		m, _ := filepath.Glob(g)
		dirs = append(dirs, m...)
	}
	if b, err := os.ReadFile(filepath.Join(home, ".conda", "environments.txt")); err == nil {
		dirs = append(dirs, strings.Fields(string(b))...)
	}
	var out []string
	for _, d := range dirs {
		if p := In(d); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ErrNone is a machine without Python.
var ErrNone = errors.New("no Python was found. Create an environment in the Python panel: uv downloads a Python for it")

// Pick is the project's Python: the user's pick, else the project's own
// environment, else the first that runs.
func Pick(ctx context.Context, root, picked string) (Interpreter, error) {
	if picked != "" {
		if info, err := os.Stat(picked); err == nil && info.IsDir() { // an environment's folder
			if p := In(picked); p != "" {
				picked = p
			}
		}
		i, err := Probe(ctx, picked)
		i.Local = inside(root, picked)
		return i, err
	}
	for _, p := range first(root) {
		if i, err := Probe(ctx, p); err == nil {
			i.Local = inside(root, p)
			return i, nil
		}
	}
	for _, p := range everywhere() {
		if i, err := Probe(ctx, p); err == nil {
			return i, nil
		}
	}
	return Interpreter{}, ErrNone
}

func inside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// List is every Python found, the project's candidates first, each
// environment once.
func List(ctx context.Context, root string) []Interpreter {
	paths := append(first(root), everywhere()...)
	found := make([]*Interpreter, len(paths))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 6)
	for n, p := range paths {
		if slices.Index(paths, p) != n {
			continue
		}
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if i, err := Probe(ctx, p); err == nil {
				i.Local = inside(root, p)
				found[n] = &i
			}
		})
	}
	wg.Wait()
	seen := map[string]bool{}
	out := []Interpreter{}
	for _, i := range found {
		if i == nil || seen[i.Prefix+i.Version] {
			continue
		}
		seen[i.Prefix+i.Version] = true
		out = append(out, *i)
	}
	return out
}
