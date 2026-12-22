// Package runconf is how a project is started: its run configurations, the
// ones found by looking at it, its tasks, and the command each comes to,
// the same for Run, Debug and Profile.
package runconf

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/settings"
)

// File holds the configurations, in the project's folder, so they can be
// committed with it.
const File = ".bmeditor-python.json"

// Config is one run configuration.
type Config struct {
	Name string `json:"name"`
	// Kind is file, module, pytest, django, flask, fastapi, script (an
	// entry point, module:function) or command (a shell command).
	Kind   string `json:"kind"`
	Target string `json:"target,omitempty"`
	Args   string `json:"args,omitempty"`
	// Env is NAME=value lines; EnvFile a .env file read before them.
	Env        []string `json:"env,omitempty"`
	EnvFile    string   `json:"envFile,omitempty"`
	Cwd        string   `json:"cwd,omitempty"`
	PythonArgs string   `json:"pythonArgs,omitempty"`
	// Origin says where it comes from: "" the file, else found (by looking
	// at the project) or task (its pyproject.toml).
	Origin string `json:"origin,omitempty"`
}

// CurrentFile is the configuration that runs the open file.
var CurrentFile = Config{Name: "Current File", Kind: "file", Target: "${file}", Origin: "found"}

type saved struct {
	Configurations []Config `json:"configurations"`
}

func Load(root string) ([]Config, error) {
	var s saved
	err := settings.ReadJSON(filepath.Join(root, File), &s)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", File, err)
	}
	return s.Configurations, nil
}

func Save(root string, list []Config) error {
	seen := map[string]bool{}
	for n := range list {
		c := &list[n]
		if c.Name = strings.TrimSpace(c.Name); c.Name == "" {
			return errors.New("a configuration needs a name")
		}
		if seen[c.Name] {
			return fmt.Errorf("two configurations are named %s", c.Name)
		}
		seen[c.Name] = true
		c.Origin = ""
	}
	if list == nil {
		list = []Config{}
	}
	return settings.WriteJSON(filepath.Join(root, File), saved{list})
}

var (
	fastapi = regexp.MustCompile(`(?m)^(\w+)\s*(?::[^=\n]+)?=\s*(?:fastapi\.)?FastAPI\(`)
	flask   = regexp.MustCompile(`(?m)^(\w+)\s*(?::[^=\n]+)?=\s*(?:flask\.)?Flask\(`)
)

// All are the saved configurations, then those found that no saved one
// covers, then the tasks, then the current file.
func All(root string) ([]Config, error) {
	list, err := Load(root)
	add := func(c Config) {
		for _, have := range list {
			if have.Kind == c.Kind && have.Target == c.Target || have.Name == c.Name {
				return
			}
		}
		list = append(list, c)
	}
	for _, c := range find(root) {
		add(c)
	}
	for _, c := range tasks(root) {
		add(c)
	}
	add(CurrentFile)
	return list, err
}

func find(root string) []Config {
	var out []Config
	add := func(name, kind, target string) {
		out = append(out, Config{Name: name, Kind: kind, Target: target, Origin: "found"})
	}
	if b, err := os.ReadFile(filepath.Join(root, "manage.py")); err == nil && strings.Contains(string(b), "django") {
		add("Django", "django", "manage.py")
	}
	var files []string
	for _, g := range []string{"*.py", "app/*.py", "src/*.py", "src/*/*.py", "api/*.py"} {
		m, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(g)))
		files = append(files, m...)
	}
	entry := func(p string) bool {
		switch strings.TrimSuffix(filepath.Base(p), ".py") {
		case "main", "app", "api", "server", "asgi", "wsgi", "run", "__init__", "application":
			return true
		}
		return false
	}
	for _, p := range files {
		if !entry(p) {
			continue
		}
		info, err := os.Stat(p)
		if err != nil || info.Size() > 1<<20 {
			continue
		}
		b, _ := os.ReadFile(p)
		mod := moduleOf(root, p)
		if m := fastapi.FindSubmatch(b); m != nil {
			add("FastAPI", "fastapi", mod+":"+string(m[1]))
		} else if m := flask.FindSubmatch(b); m != nil {
			add("Flask", "flask", mod+":"+string(m[1]))
		}
	}
	for _, n := range []string{"main.py", "app.py", "run.py", "src/main.py"} {
		if isFile(filepath.Join(root, filepath.FromSlash(n))) {
			add(n, "file", n)
			break
		}
	}
	for _, g := range []string{"*", "src/*"} {
		m, _ := filepath.Glob(filepath.Join(root, filepath.FromSlash(g), "__main__.py"))
		for _, p := range m {
			mod := moduleOf(root, filepath.Dir(p))
			add("python -m "+mod, "module", mod)
		}
	}
	// Two of a name (two FastAPI apps) are told apart by their target.
	names := map[string]int{}
	for _, c := range out {
		names[c.Name]++
	}
	for n := range out {
		if names[out[n].Name] > 1 {
			out[n].Name += " " + out[n].Target
		}
	}
	return out
}

func isFile(p string) bool { info, err := os.Stat(p); return err == nil && !info.IsDir() }

// moduleOf is a file's module name as imported from root, or from src.
func moduleOf(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return ""
	}
	rel = strings.TrimSuffix(strings.TrimPrefix(filepath.ToSlash(rel), "src/"), ".py")
	return strings.ReplaceAll(strings.TrimSuffix(rel, "/__init__"), "/", ".")
}

// tasks are pyproject.toml's entry points, and the tasks of taskipy and
// poe that are plain commands.
func tasks(root string) []Config {
	var p struct {
		Project struct {
			Scripts map[string]string `toml:"scripts"`
		} `toml:"project"`
		Tool struct {
			Taskipy struct {
				Tasks map[string]any `toml:"tasks"`
			} `toml:"taskipy"`
			Poe struct {
				Tasks map[string]any `toml:"tasks"`
			} `toml:"poe"`
			Poetry struct {
				Scripts map[string]any `toml:"scripts"`
			} `toml:"poetry"`
		} `toml:"tool"`
	}
	if _, err := toml.DecodeFile(filepath.Join(root, "pyproject.toml"), &p); err != nil {
		return nil
	}
	var out []Config
	for n, t := range p.Project.Scripts {
		out = append(out, Config{Name: n, Kind: "script", Target: t, Origin: "task"})
	}
	for n, t := range p.Tool.Poetry.Scripts {
		if s, ok := t.(string); ok {
			out = append(out, Config{Name: n, Kind: "script", Target: s, Origin: "task"})
		}
	}
	for _, m := range []map[string]any{p.Tool.Taskipy.Tasks, p.Tool.Poe.Tasks} {
		for n, t := range m {
			if table, ok := t.(map[string]any); ok {
				t = table["cmd"]
			}
			if s, ok := t.(string); ok {
				out = append(out, Config{Name: n, Kind: "command", Target: s, Origin: "task"})
			}
		}
	}
	slices.SortFunc(out, func(a, b Config) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// Purpose is what the program is started for: a server reloads itself when
// it is run, but not under a debugger or profiler, which follow one process.
type Purpose string

const (
	Run     Purpose = "run"
	Debug   Purpose = "debug"
	Profile Purpose = "profile"
)

// Launch is a program ready to start.
type Launch struct {
	Python     string
	PythonArgs []string
	Mode       string // program, module, code or shell
	What       string // the file, the module, the code, the command
	Args       []string
	Env        []string
	Dir        string
	Title      string
}

// ErrNoFile is Current File without a Python file open.
var ErrNoFile = errors.New("open a Python file to run, or pick a run configuration")

// Resolve is c as a program to start. file is the open file.
func Resolve(c Config, root, file string, i interp.Interpreter, p Purpose) (Launch, error) {
	fill := func(s string) string {
		return strings.NewReplacer("${workspaceFolder}", root, "${file}", file, "${fileDirname}", filepath.Dir(file)).Replace(s)
	}
	at := func(s string) string {
		if s = settings.Home(fill(s)); !filepath.IsAbs(s) {
			s = filepath.Join(root, s)
		}
		return s
	}
	l := Launch{Python: i.Path, Dir: root, Title: c.Name}
	if c.Cwd != "" {
		l.Dir = at(c.Cwd)
	}
	var err error
	if l.Args, err = Split(fill(c.Args)); err != nil {
		return l, err
	}
	if l.PythonArgs, err = Split(fill(c.PythonArgs)); err != nil {
		return l, err
	}
	target := fill(strings.TrimSpace(c.Target))
	if target == "" && c.Kind != "pytest" && c.Kind != "django" && (c.Kind != "file" || c.Target != "${file}") {
		return l, fmt.Errorf("%s does not say what to run", c.Name)
	}
	needsSrc := false
	switch c.Kind {
	case "file":
		if target == "" {
			return l, ErrNoFile
		}
		l.Mode, l.What = "program", at(target)
		if !isFile(l.What) {
			return l, fmt.Errorf("%s is not there", l.What)
		}
		if c.Target == "${file}" {
			l.Title = filepath.Base(file)
		}
	case "module":
		l.Mode, l.What, needsSrc = "module", target, true
	case "pytest":
		l.Mode, l.What = "module", "pytest"
		if target != "" {
			l.Args = append([]string{target}, l.Args...)
		}
	case "django":
		if target == "" {
			target = "manage.py"
		}
		l.Mode, l.What = "program", at(target)
		if len(l.Args) == 0 {
			l.Args = []string{"runserver"}
		}
		if p != Run && l.Args[0] == "runserver" && !slices.Contains(l.Args, "--noreload") {
			l.Args = append(l.Args, "--noreload")
		}
	case "flask":
		l.Mode, l.What, needsSrc = "module", "flask", true
		own := []string{"--app", target, "run"}
		if p == Run {
			own = []string{"--app", target, "--debug", "run"}
		} else {
			own = append(own, "--no-debugger", "--no-reload")
		}
		l.Args = append(own, l.Args...)
	case "fastapi":
		l.Mode, l.What, needsSrc = "module", "uvicorn", true
		own := []string{target}
		if p == Run && !slices.Contains(l.Args, "--reload") && !slices.Contains(l.Args, "--workers") {
			own = append(own, "--reload")
		}
		if p != Run {
			l.Args = slices.DeleteFunc(l.Args, func(a string) bool { return a == "--reload" })
		}
		l.Args = append(own, l.Args...)
	case "script":
		mod, fn, ok := strings.Cut(target, ":")
		if fn, _, _ = strings.Cut(fn, "["); !ok || !entryPoint.MatchString(mod+"."+strings.TrimSpace(fn)) {
			return l, fmt.Errorf("%s: %q is not module:function", c.Name, target)
		}
		l.Mode, needsSrc = "code", true
		l.What = fmt.Sprintf("import sys, importlib, functools; sys.argv[0] = %q; sys.exit(functools.reduce(getattr, %q.split('.'), importlib.import_module(%q))())", c.Name, strings.TrimSpace(fn), mod)
	case "command":
		if p != Run {
			return l, fmt.Errorf("%s is a shell command: it can be run, not %s", c.Name, map[Purpose]string{Debug: "debugged", Profile: "profiled"}[p])
		}
		l.Mode, l.What = "shell", target
		if a := strings.TrimSpace(fill(c.Args)); a != "" {
			l.What += " " + a
		}
	default:
		return l, fmt.Errorf("%s: no kind of configuration is named %q", c.Name, c.Kind)
	}
	l.Env = BaseEnv(i)
	if needsSrc {
		if src := filepath.Join(root, "src"); isDir(src) {
			path := src
			if have := os.Getenv("PYTHONPATH"); have != "" {
				path += string(os.PathListSeparator) + have
			}
			l.Env = append(l.Env, "PYTHONPATH="+path)
		}
	}
	if c.EnvFile != "" {
		b, err := os.ReadFile(at(c.EnvFile))
		if err != nil {
			return l, fmt.Errorf("%s: %w", c.Name, err)
		}
		l.Env = append(l.Env, Dotenv(string(b))...)
	}
	for _, e := range c.Env {
		if k, _, ok := strings.Cut(e, "="); ok && strings.TrimSpace(k) != "" {
			l.Env = append(l.Env, strings.TrimSpace(fill(e)))
		}
	}
	return l, nil
}

var entryPoint = regexp.MustCompile(`^[A-Za-z_][\w.]*$`)

func isDir(p string) bool { info, err := os.Stat(p); return err == nil && info.IsDir() }

// BaseEnv is what an activated environment sets, and output that comes as
// it is printed.
func BaseEnv(i interp.Interpreter) []string {
	path := i.Bin()
	if runtime.GOOS == "windows" && !i.Venv { // conda's and python.org's
		path += ";" + filepath.Join(i.Prefix, "Scripts") + ";" + filepath.Join(i.Prefix, "Library", "bin")
	}
	env := []string{"PYTHONUNBUFFERED=1", "PYTHONIOENCODING=utf-8", "PATH=" + path + string(os.PathListSeparator) + os.Getenv("PATH")}
	if i.Venv {
		env = append(env, "VIRTUAL_ENV="+i.Prefix)
	}
	return env
}

// Command is the launch as a process.
func (l Launch) Command() proc.Command {
	argv := append([]string{l.Python}, l.PythonArgs...)
	switch l.Mode {
	case "program":
		argv = append(argv, l.What)
	case "module":
		argv = append(argv, "-m", l.What)
	case "code":
		argv = append(argv, "-c", l.What)
	case "shell":
		argv = []string{"/bin/sh", "-c", l.What}
		if runtime.GOOS == "windows" {
			argv = append([]string{"cmd", "/d", "/s", "/c"}, l.What)
		}
		return proc.Command{Argv: argv, Dir: l.Dir, Env: l.Env}
	}
	return proc.Command{Argv: append(argv, l.Args...), Dir: l.Dir, Env: l.Env}
}

// DebugArgs is the launch as debugpy takes it.
func (l Launch) DebugArgs(justMyCode bool) map[string]any {
	env := map[string]string{}
	for _, e := range l.Env {
		k, v, _ := strings.Cut(e, "=")
		env[k] = v
	}
	args := l.Args
	if args == nil {
		args = []string{}
	}
	return map[string]any{
		"python": append([]string{l.Python}, l.PythonArgs...),
		l.Mode:   l.What, "args": args, "env": env, "cwd": l.Dir, "justMyCode": justMyCode,
	}
}

// Wrapped runs the same program under one of the extension's scripts:
// script [own...] -- mode what args.
func (l Launch) Wrapped(script string, own ...string) proc.Command {
	argv := append([]string{l.Python}, l.PythonArgs...)
	argv = append(append(append(argv, script), own...), "--", l.Mode, l.What)
	return proc.Command{Argv: append(argv, l.Args...), Dir: l.Dir, Env: l.Env}
}
