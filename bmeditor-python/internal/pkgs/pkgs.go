// Package pkgs lists and changes an environment's packages, with uv or pip.
package pkgs

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/proc"
)

//go:embed installed.py
var installedScript string

type Package struct {
	Name     string   `json:"name"`
	Version  string   `json:"version"`
	Summary  string   `json:"summary"`
	Requires []string `json:"requires"`
	URL      string   `json:"url,omitempty"`
	Editable bool     `json:"editable,omitempty"`
	Top      bool     `json:"top"` // no other package needs it
	Latest   string   `json:"latest,omitempty"`
}

// Kind is how packages are managed.
type Kind string

const (
	UVProject Kind = "uv project" // pyproject.toml and uv.lock: uv add, uv sync
	UVPip     Kind = "uv pip"
	Pip       Kind = "pip"
)

type Manager struct {
	Kind Kind
	UV   string // uv's path, for the uv kinds
	Root string
}

// Choose picks the manager: setting is auto, uv or pip, uv the uv there is.
func Choose(root, setting, uv string) Manager {
	m := Manager{Kind: Pip, UV: uv, Root: root}
	if setting == "pip" {
		return m
	}
	p := readPyproject(root)
	locked := exists(filepath.Join(root, "uv.lock"))
	switch {
	case locked || p.Tool.UV != nil || setting == "uv" && p.Project != nil:
		m.Kind = UVProject
	case setting == "uv" || uv != "":
		m.Kind = UVPip
	}
	return m
}

type pyproject struct {
	Project map[string]any `toml:"project"`
	Tool    struct {
		UV map[string]any `toml:"uv"`
	} `toml:"tool"`
}

func readPyproject(root string) pyproject {
	var p pyproject
	_, _ = toml.DecodeFile(filepath.Join(root, "pyproject.toml"), &p)
	return p
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// NeedsUV says the commands need a uv that is not there yet.
func (m Manager) NeedsUV() bool { return m.Kind != Pip && m.UV == "" }

func (m Manager) command(argv ...string) proc.Command {
	return proc.Command{Argv: argv, Dir: m.Root, Env: []string{"PIP_DISABLE_PIP_VERSION_CHECK=1", "NO_COLOR=1", "PYTHONUTF8=1"}}
}

// project is a uv project command, on the environment the interpreter is
// in when that is not the project's .venv.
func (m Manager) project(i interp.Interpreter, args ...string) proc.Command {
	c := m.command(append([]string{m.UV}, args...)...)
	if i.Venv {
		c.Env = append(c.Env, "UV_PROJECT_ENVIRONMENT="+i.Prefix)
	}
	return c
}

func (m Manager) pip(i interp.Interpreter, args ...string) proc.Command {
	if m.Kind == Pip {
		return m.command(append([]string{i.Path, "-m", "pip"}, args...)...)
	}
	return m.command(append(append([]string{m.UV, "pip"}, args...), "--python", i.Path)...)
}

var name = regexp.MustCompile(`^[A-Za-z0-9]`)

// ErrName is something that is not a package to install.
var ErrName = errors.New("give package names, such as requests or \"django>=5\"")

func check(specs []string) error {
	if len(specs) == 0 {
		return ErrName
	}
	for _, s := range specs { // an option would be taken as one
		if !name.MatchString(s) {
			return fmt.Errorf("%q: %w", s, ErrName)
		}
	}
	return nil
}

func (m Manager) Install(i interp.Interpreter, specs []string, dev bool) (proc.Command, error) {
	if err := check(specs); err != nil {
		return proc.Command{}, err
	}
	if m.Kind == UVProject {
		args := []string{"add"}
		if dev {
			args = append(args, "--dev")
		}
		return m.project(i, append(args, specs...)...), nil
	}
	return m.pip(i, append([]string{"install"}, specs...)...), nil
}

func (m Manager) Upgrade(i interp.Interpreter, names []string) (proc.Command, error) {
	if err := check(names); err != nil {
		return proc.Command{}, err
	}
	if m.Kind == UVProject {
		args := []string{"sync"}
		for _, n := range names {
			args = append(args, "--upgrade-package", n)
		}
		return m.project(i, args...), nil
	}
	return m.pip(i, append([]string{"install", "--upgrade"}, names...)...), nil
}

func (m Manager) Uninstall(i interp.Interpreter, names []string) (proc.Command, error) {
	if err := check(names); err != nil {
		return proc.Command{}, err
	}
	if m.Kind == UVProject {
		return m.project(i, append([]string{"remove"}, names...)...), nil
	}
	if m.Kind == Pip {
		return m.pip(i, append([]string{"uninstall", "-y"}, names...)...), nil
	}
	return m.pip(i, append([]string{"uninstall"}, names...)...), nil
}

// InstallFile installs a requirements file. A uv project keeps its own
// list, so the file's packages go into it.
func (m Manager) InstallFile(i interp.Interpreter, file string) proc.Command {
	if m.Kind == UVProject {
		return m.project(i, "add", "-r", file)
	}
	return m.pip(i, "install", "-r", file)
}

// Sync makes the environment what the project says.
func (m Manager) Sync(i interp.Interpreter) (proc.Command, error) {
	if m.Kind == UVProject {
		return m.project(i, "sync"), nil
	}
	if p := readPyproject(m.Root); p.Project != nil {
		return m.pip(i, "install", "-e", "."), nil
	}
	return proc.Command{}, errors.New("sync needs a pyproject.toml with a [project] table; install requirements.txt instead")
}

func (m Manager) Lock(i interp.Interpreter) (proc.Command, error) {
	if m.Kind != UVProject {
		return proc.Command{}, errors.New("only a uv project has a lock file")
	}
	return m.project(i, "lock"), nil
}

// Script runs one of the extension's scripts in an environment and answers
// what it printed.
func Script(ctx context.Context, python, script, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, python, append([]string{"-I", "-X", "utf8", "-c", script}, args...)...)
	cmd.Dir = dir
	proc.Hide(cmd)
	return output(cmd)
}

func output(cmd *exec.Cmd) ([]byte, error) {
	out, err := cmd.Output()
	var ee *exec.ExitError
	if errors.As(err, &ee) && len(ee.Stderr) > 0 {
		text := strings.TrimSpace(string(ee.Stderr))
		return nil, errors.New(text[strings.LastIndexByte(text, '\n')+1:])
	}
	return out, err
}

func List(ctx context.Context, i interp.Interpreter) ([]Package, error) {
	b, err := Script(ctx, i.Path, installedScript, "")
	if err != nil {
		return nil, fmt.Errorf("list packages: %w", err)
	}
	var out []Package
	return out, json.Unmarshal(b, &out)
}

// Outdated is the newest version of each package that has a newer one.
func (m Manager) Outdated(ctx context.Context, i interp.Interpreter) (map[string]string, error) {
	c := m.pip(i, "list", "--outdated", "--format", "json")
	cmd := exec.CommandContext(ctx, c.Argv[0], c.Argv[1:]...)
	cmd.Dir, cmd.Env = c.Dir, append(os.Environ(), c.Env...)
	proc.Hide(cmd)
	b, err := output(cmd)
	if err != nil {
		return nil, fmt.Errorf("look for newer versions: %w", err)
	}
	var list []struct {
		Name   string `json:"name"`
		Latest string `json:"latest_version"`
	}
	if err := json.Unmarshal(b, &list); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, p := range list {
		out[Normal(p.Name)] = p.Latest
	}
	return out, nil
}

var separators = regexp.MustCompile(`[-_.]+`)

// Normal is a package's name as indexes compare it.
func Normal(name string) string { return strings.ToLower(separators.ReplaceAllString(name, "-")) }
