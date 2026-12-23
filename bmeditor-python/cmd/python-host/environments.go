package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"bmeditor-python/bmext/host"
	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/pkgs"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/reqs"
)

// A step is one command of a job, made when its turn comes: uv may have
// been installed by then.
type step func(ctx context.Context) (proc.Command, error)

// start runs a job on the environment and answers at once. It tells:
//
//	py/job        {name}            it began
//	py/job-output {stream, text}
//	py/job-end    {name, error}     the environment may have changed
func (st *state) start(name string, steps ...step) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.job != "" {
		return &host.Error{Code: "BUSY", Message: st.job + " is still running."}
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.job, st.cancelJob = name, cancel
	st.notify("py/job", map[string]string{"name": name})
	go func() {
		defer cancel()
		err := st.steps(ctx, steps)
		if ctx.Err() != nil {
			err = errors.New("stopped")
		}
		st.mu.Lock()
		st.job = ""
		st.mu.Unlock()
		text := ""
		if err != nil {
			text = err.Error()
			st.jobOutput("stderr", text+"\n")
		}
		st.notify("py/job-end", map[string]string{"name": name, "error": text})
	}()
	return nil
}

func (st *state) jobOutput(stream, text string) {
	st.notify("py/job-output", map[string]string{"stream": stream, "text": text})
}

func (st *state) steps(ctx context.Context, steps []step) error {
	for _, s := range steps {
		c, err := s(ctx)
		if err != nil {
			return err
		}
		if len(c.Argv) == 0 {
			continue
		}
		st.jobOutput("info", "> "+commandLine(c.Argv)+"\n")
		cmd := exec.Command(c.Argv[0], c.Argv[1:]...)
		cmd.Dir, cmd.Env = c.Dir, append(os.Environ(), c.Env...)
		proc.Group(cmd)
		wait, err := proc.StartPiped(cmd, st.jobOutput)
		if err != nil {
			return err
		}
		stop := context.AfterFunc(ctx, func() { proc.Kill(cmd) })
		err = wait()
		stop()
		if err != nil {
			return fmt.Errorf("%s failed: %w", filepath.Base(c.Argv[0]), err)
		}
	}
	return nil
}

func (st *state) stopJob() {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.cancelJob != nil {
		st.cancelJob()
	}
}

func commandLine(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		out[i] = a
		if a == "" || strings.ContainsAny(a, " \t\"'") {
			out[i] = fmt.Sprintf("%q", a)
		}
	}
	return strings.Join(out, " ")
}

func (st *state) progress(text string, pct int) {
	if pct < 0 {
		st.jobOutput("info", text+"\n")
	} else if pct%25 == 0 {
		st.jobOutput("info", fmt.Sprintf("%s: %d%%\n", text, pct))
	}
}

// change starts a job that changes the packages, after the checks they
// all need.
func (st *state) change(e env, name string, make func(m pkgs.Manager) (proc.Command, error)) error {
	m := e.man
	if m.Kind != pkgs.UVProject { // a uv project makes its own .venv
		if e.err != nil {
			return &host.Error{Code: "NEED_ENV", Message: "There is no Python environment here yet."}
		}
		if !e.py.Isolated() {
			return &host.Error{Code: "NEED_ENV", Message: "This is the system's Python (" + e.py.Path + "), which other programs use."}
		}
		if m.Kind == pkgs.Pip && !e.py.Pip {
			return &host.Error{Code: "NO_PIP", Message: "This environment has no pip. Set the package manager to uv in Settings, or create the environment again."}
		}
	}
	return st.start(name, func(ctx context.Context) (proc.Command, error) {
		if m.NeedsUV() {
			uv, err := st.tools(e.set).UV(ctx, st.progress)
			if err != nil {
				return proc.Command{}, err
			}
			m.UV = uv
		}
		return make(m)
	})
}

var version = regexp.MustCompile(`^3\.\d+(\.\d+)?$`)

type createParams struct {
	Name     string `json:"name"`   // the folder, .venv
	Python   string `json:"python"` // an interpreter's path, a version uv downloads, or "" for any
	Recreate bool   `json:"recreate"`
}

// create makes a virtual environment in the project and picks it.
func (st *state) create(e env, p createParams) error {
	if p.Name == "" {
		p.Name = ".venv"
	}
	if p.Name != filepath.Base(p.Name) || p.Name == "." || p.Name == ".." {
		return errors.New("give the environment a plain folder name, such as .venv")
	}
	dir := filepath.Join(e.root, p.Name)
	if _, err := os.Stat(dir); err == nil {
		if !isVenv(dir) {
			return fmt.Errorf("%s is there and is not a virtual environment", p.Name)
		}
		if !p.Recreate {
			return &host.Error{Code: "EXISTS", Message: p.Name + " is there already."}
		}
	}
	if p.Python != "" && !version.MatchString(p.Python) && !filepath.IsAbs(p.Python) {
		return fmt.Errorf("%q is neither a Python version nor a path", p.Python)
	}
	seed := e.man.Kind == pkgs.Pip
	steps := []step{func(ctx context.Context) (proc.Command, error) {
		c := proc.Command{Dir: e.root}
		if filepath.IsAbs(p.Python) && inside(dir, p.Python) {
			// Recreated from itself: from the Python it was made from.
			i, err := interp.Probe(ctx, p.Python)
			if err != nil {
				p.Python = ""
			} else {
				p.Python = i.Minor
			}
		}
		// Plain pip users get Python's own venv, where it works: Debian's
		// Python comes without ensurepip.
		if seed && filepath.IsAbs(p.Python) {
			if _, err := pkgs.Script(ctx, p.Python, "import venv, ensurepip", ""); err == nil {
				c.Argv = []string{p.Python, "-m", "venv", "--clear", dir}
				return c, nil
			}
		}
		uv, err := st.tools(e.set).UV(ctx, st.progress)
		if err != nil {
			return c, err
		}
		c.Argv = []string{uv, "venv", "--clear", "--no-project"}
		if seed {
			c.Argv = append(c.Argv, "--seed")
		}
		if p.Python != "" {
			c.Argv = append(c.Argv, "--python", p.Python)
		}
		c.Argv = append(c.Argv, dir)
		return c, nil
	}, func(context.Context) (proc.Command, error) {
		python := interp.In(dir)
		if python == "" {
			return proc.Command{}, fmt.Errorf("%s was made without a Python", p.Name)
		}
		if err := st.pick(e.root, func(k *picks) { k.Interpreter = python }); err != nil {
			return proc.Command{}, err
		}
		if e.man.Kind != pkgs.UVProject {
			return proc.Command{}, nil
		}
		m := e.man
		m.UV = st.tools(e.set).FindUV()
		return m.Sync(interp.Interpreter{Path: python, Prefix: dir, Venv: true})
	}}
	return st.start("Create "+p.Name, steps...)
}

func isVenv(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "pyvenv.cfg"))
	return err == nil && !info.IsDir()
}

func inside(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// remove deletes a virtual environment, one in the project only.
func (st *state) remove(e env, prefix string) error {
	prefix = filepath.Clean(prefix)
	if !inside(e.root, prefix) || !isVenv(prefix) {
		return errors.New("only a virtual environment inside the project can be deleted here")
	}
	if info, err := os.Lstat(prefix); err != nil || !info.IsDir() {
		return errors.New("that environment is a link: delete it where it is")
	}
	if err := os.RemoveAll(prefix); err != nil {
		return err
	}
	return st.pick(e.root, func(k *picks) {
		if inside(prefix, k.Interpreter) {
			k.Interpreter = ""
		}
	})
}

// downloadable are the Python versions uv can install, newest first, as
// 3.13; the usual ones when there is no uv to ask yet.
func downloadable(ctx context.Context, uv string) []string {
	usual := []string{"3.14", "3.13", "3.12", "3.11", "3.10"}
	if uv == "" {
		return usual
	}
	cmd := exec.CommandContext(ctx, uv, "python", "list", "--only-downloads", "--output-format", "json")
	proc.Hide(cmd)
	b, err := cmd.Output()
	var list []struct {
		Version        string `json:"version"`
		Implementation string `json:"implementation"`
	}
	if err != nil || json.Unmarshal(b, &list) != nil {
		return usual
	}
	var out []string
	for _, v := range list {
		parts := strings.SplitN(v.Version, ".", 3)
		if v.Implementation != "cpython" || len(parts) < 3 || strings.Trim(parts[2], "0123456789") != "" {
			continue // PyPy, or an alpha
		}
		if m := parts[0] + "." + parts[1]; !slices.Contains(out, m) {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return usual
	}
	return out
}

func (st *state) registerEnvironments() {
	handle(st, "interpreters", func(ctx context.Context, e env, _ none) (any, error) {
		return map[string]any{"found": interp.List(ctx, e.root), "download": downloadable(ctx, st.tools(e.set).FindUV())}, nil
	})
	handle(st, "setInterpreter", func(ctx context.Context, e env, p struct{ Path string }) (any, error) {
		if p.Path != "" {
			i, err := interp.Pick(ctx, e.root, p.Path)
			if err != nil {
				return nil, err
			}
			p.Path = i.Path
		}
		if err := st.pick(e.root, func(k *picks) { k.Interpreter = p.Path }); err != nil {
			return nil, err
		}
		st.changed(true)
		return nil, nil
	})
	handle(st, "setLevel", func(_ context.Context, e env, p struct{ Level string }) (any, error) {
		if !slices.Contains([]string{"", "off", "basic", "standard", "strict"}, p.Level) {
			return nil, fmt.Errorf("no level %q", p.Level)
		}
		if err := st.pick(e.root, func(k *picks) { k.Level = p.Level }); err != nil {
			return nil, err
		}
		st.changed(false) // the language server starts again: the settings changed
		return nil, nil
	})
	handle(st, "createEnvironment", func(_ context.Context, e env, p createParams) (any, error) { return nil, st.create(e, p) })
	handle(st, "deleteEnvironment", func(_ context.Context, e env, p struct{ Prefix string }) (any, error) {
		if err := st.remove(e, p.Prefix); err != nil {
			return nil, err
		}
		st.changed(true)
		return nil, nil
	})

	handle(st, "packages", func(ctx context.Context, e env, _ none) (any, error) {
		if e.err != nil {
			return []pkgs.Package{}, nil
		}
		return pkgs.List(ctx, e.py)
	})
	handle(st, "outdated", func(ctx context.Context, e env, _ none) (any, error) {
		if e.err != nil {
			return map[string]string{}, nil
		}
		if e.man.NeedsUV() {
			return nil, errors.New("uv is not installed yet")
		}
		return e.man.Outdated(ctx, e.py)
	})
	type names struct {
		Names []string `json:"names"`
		Dev   bool     `json:"dev"`
	}
	handle(st, "install", func(_ context.Context, e env, p names) (any, error) {
		return nil, st.change(e, "Install "+strings.Join(p.Names, ", "), func(m pkgs.Manager) (proc.Command, error) { return m.Install(e.py, p.Names, p.Dev) })
	})
	handle(st, "upgrade", func(_ context.Context, e env, p names) (any, error) {
		return nil, st.change(e, "Upgrade "+strings.Join(p.Names, ", "), func(m pkgs.Manager) (proc.Command, error) { return m.Upgrade(e.py, p.Names) })
	})
	handle(st, "uninstall", func(_ context.Context, e env, p names) (any, error) {
		return nil, st.change(e, "Uninstall "+strings.Join(p.Names, ", "), func(m pkgs.Manager) (proc.Command, error) { return m.Uninstall(e.py, p.Names) })
	})
	handle(st, "sync", func(_ context.Context, e env, _ none) (any, error) {
		return nil, st.change(e, "Sync", func(m pkgs.Manager) (proc.Command, error) { return m.Sync(e.py) })
	})
	handle(st, "lock", func(_ context.Context, e env, _ none) (any, error) {
		return nil, st.change(e, "Lock", func(m pkgs.Manager) (proc.Command, error) { return m.Lock(e.py) })
	})
	type file struct {
		File string `json:"file"`
		Text string `json:"text"`
	}
	handle(st, "installRequirements", func(_ context.Context, e env, p file) (any, error) {
		if !filepath.IsAbs(p.File) {
			p.File = filepath.Join(e.root, p.File)
		}
		return nil, st.change(e, "Install "+filepath.Base(p.File), func(m pkgs.Manager) (proc.Command, error) { return m.InstallFile(e.py, p.File), nil })
	})

	// requirements is the text of a requirements file, for the frontend to
	// ask about before writeRequirements writes it.
	handle(st, "requirements", func(ctx context.Context, e env, p struct{ From string }) (any, error) {
		if e.err != nil {
			return nil, e.err
		}
		if p.From == "imports" {
			return reqs.FromImports(ctx, e.py, e.root)
		}
		have, err := pkgs.List(ctx, e.py)
		if err != nil {
			return nil, err
		}
		return reqs.Scan{Text: reqs.Freeze(have, p.From == "all"), Unknown: []string{}}, nil
	})
	handle(st, "writeRequirements", func(_ context.Context, e env, p file) (any, error) {
		path := filepath.Join(e.root, p.File)
		if !inside(e.root, path) || filepath.Ext(path) != ".txt" {
			return nil, errors.New("a requirements file is a .txt in the project")
		}
		return map[string]string{"path": path}, os.WriteFile(path, []byte(p.Text), 0o644)
	})

	st.s.Handle("stopJob", func(context.Context, json.RawMessage) (any, error) { st.stopJob(); return nil, nil })
}
