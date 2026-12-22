// Package makeproj is the provider for a folder built by a Makefile. The
// editor runs Make's targets itself (the Make group of the top bar); this
// adds what Make does not say: what compiles each file, for clangd, read
// from a dry run (make -n) as compiledb does, and the programs it links,
// to run and debug.
package makeproj

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

// Provider reads Makefile projects.
type Provider struct{}

func (Provider) ID() string { return "make" }

var makefiles = []string{"GNUmakefile", "makefile", "Makefile"}

// Makefile is the folder's Makefile, as make would pick it.
func Makefile(root string) string {
	for _, name := range makefiles {
		path := filepath.Join(root, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// Detect fits any folder with a Makefile; a CMake project (which may have
// one it generated) and a solution score higher.
func (Provider) Detect(root string) int {
	if Makefile(root) != "" {
		return 25
	}
	return 0
}

// dryRunWait is how long the dry run may take.
var dryRunWait = 30 * time.Second

type loaded struct {
	commands []model.Command
}

func (Provider) Load(ctx context.Context, root string, o provider.Options) (*model.Workspace, error) {
	mk := Makefile(root)
	if mk == "" {
		return nil, fmt.Errorf("no Makefile in %s", root)
	}
	name := filepath.Base(root)
	ws := &model.Workspace{System: "make", Root: root, Name: name, State: "ready"}
	cache := &loaded{}
	ws.Cache = cache
	out, err := dryRun(ctx, root, o.Settings)
	if err != nil {
		ws.Problems = append(ws.Problems, "make -n: "+err.Error())
	}
	run := Parse(out, root)
	cache.commands = run.Commands
	for _, p := range run.Programs {
		ws.Targets = append(ws.Targets, model.Target{ID: filepath.Base(p), Name: filepath.Base(p), Artifact: p, Dir: root, Runnable: true})
	}
	if program := strings.TrimSpace(o.Settings.Raw["program"]); program != "" {
		if !filepath.IsAbs(program) {
			program = filepath.Join(root, program)
		}
		ws.Targets = append([]model.Target{{ID: filepath.Base(program), Name: filepath.Base(program), Artifact: program, Dir: root, Args: compdb.SplitCommand(o.Settings.Raw["programArgs"]), Runnable: true}}, ws.Targets...)
	}
	ws.Startup = provider.Startup(ws.Targets, o.Settings)
	files, empty := model.Scan(root, 20000)
	for _, c := range run.Commands {
		files = append(files, c.File)
	}
	project := &model.Item{Kind: model.KindProject, Name: name, Path: mk, Dir: root, Children: model.FileTree(root, files, empty...),
		Project: &model.ProjectInfo{ID: ws.Startup, Type: "Makefile", Output: startupArtifact(ws), Built: true}}
	ws.Solution = &model.Solution{Path: mk, Name: name, Items: []*model.Item{project}}
	return ws, nil
}

func startupArtifact(ws *model.Workspace) string {
	for _, t := range ws.Targets {
		if t.ID == ws.Startup {
			return t.Artifact
		}
	}
	return ""
}

// dryRun is make's output for building everything (-B), without building
// (-n), past errors (-k), with the folders it enters (-w).
func dryRun(ctx context.Context, root string, s settings.Settings) (string, error) {
	bin := toolchain.Make(s.Raw["makePath"])
	if bin == "" {
		return "", errors.New("make was not found")
	}
	ctx, cancel := context.WithTimeout(ctx, dryRunWait)
	defer cancel()
	args := append([]string{"-n", "-B", "-k", "-w"}, settings.List(s.Raw["makeArgs"])...)
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	var out bytes.Buffer
	cmd.Stdout = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return out.String(), fmt.Errorf("took longer than %s", dryRunWait)
	}
	// make -k exits non-zero when a rule fails, which a dry run of a
	// project with errors still describes well enough.
	if err != nil && out.Len() == 0 {
		return "", err
	}
	return out.String(), nil
}

// Run is what a dry run says.
type Run struct {
	Commands []model.Command
	Programs []string // what it links, absolute
}

var (
	enter     = regexp.MustCompile(`^\S*make(?:\[\d+\])?: Entering directory [` + "`" + `'"](.+)['"]$`)
	leave     = regexp.MustCompile(`^\S*make(?:\[\d+\])?: Leaving directory`)
	compilers = regexp.MustCompile(`^(?:.*-)?(?:gcc|g\+\+|cc|c\+\+|clang|clang\+\+|clang-cl|cl|icc|icpc|icx|icpx|tcc)(?:-\d+(?:\.\d+)*)?(?:\.exe)?$`)
	wrappers  = map[string]bool{"ccache": true, "sccache": true, "distcc": true, "env": true}
	sources   = map[string]bool{".c": true, ".cc": true, ".cpp": true, ".cxx": true, ".c++": true, ".m": true, ".mm": true, ".cppm": true, ".ixx": true}
)

// Parse reads a dry run's output: the compiler calls with the folder each
// runs in, and what they link.
func Parse(out, root string) Run {
	var run Run
	byFile := map[string]int{}
	dirs := []string{root}
	seenProgram := map[string]bool{}
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	var pending strings.Builder
	for sc.Scan() {
		line := sc.Text()
		if strings.HasSuffix(line, `\`) {
			pending.WriteString(strings.TrimSuffix(line, `\`))
			pending.WriteByte(' ')
			continue
		}
		pending.WriteString(line)
		line = strings.TrimSpace(pending.String())
		pending.Reset()
		if m := enter.FindStringSubmatch(line); m != nil {
			dirs = append(dirs, m[1])
			continue
		}
		if leave.MatchString(line) {
			if len(dirs) > 1 {
				dirs = dirs[:len(dirs)-1]
			}
			continue
		}
		cwd := dirs[len(dirs)-1]
		for _, part := range commands(line) {
			argv := compdb.SplitCommand(part)
			for len(argv) > 0 && (wrappers[filepath.Base(argv[0])] || strings.Contains(argv[0], "=") && !strings.HasPrefix(argv[0], "-")) {
				argv = argv[1:] // ccache gcc, or VAR=value gcc
			}
			if len(argv) == 0 {
				continue
			}
			if filepath.Base(argv[0]) == "cd" && len(argv) > 1 {
				cwd = abs(cwd, argv[1])
				continue
			}
			if !compilers.MatchString(filepath.Base(argv[0])) {
				continue
			}
			if file := sourceOf(argv); file != "" {
				c := model.Command{Directory: cwd, File: abs(cwd, file), Arguments: argv}
				if i, ok := byFile[c.File]; ok {
					run.Commands[i] = c
				} else {
					byFile[c.File] = len(run.Commands)
					run.Commands = append(run.Commands, c)
				}
			} else if prog := linked(argv); prog != "" {
				p := abs(cwd, prog)
				if !seenProgram[p] {
					seenProgram[p] = true
					run.Programs = append(run.Programs, p)
				}
			}
		}
	}
	return run
}

// commands splits a shell line at &&, || and ;, outside quotes.
func commands(line string) []string {
	var out []string
	var cur strings.Builder
	quote := byte(0)
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
		case c == '"' || c == '\'':
			quote = c
			cur.WriteByte(c)
		case c == ';', (c == '&' || c == '|') && i+1 < len(line) && line[i+1] == c:
			if c != ';' {
				i++
			}
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, cur.String())
}

// sourceOf is the source a compile-only call (-c) compiles.
func sourceOf(argv []string) string {
	compileOnly := false
	file := ""
	for i := 1; i < len(argv); i++ {
		a := argv[i]
		switch {
		case a == "-c" || a == "/c":
			compileOnly = true
		case a == "-o" || a == "-MF" || a == "-MT" || a == "-MQ" || a == "-include" || a == "-isystem" || a == "-I" || a == "-x" || a == "-D":
			i++ // its value follows
		case !strings.HasPrefix(a, "-") && sources[strings.ToLower(filepath.Ext(a))]:
			file = a
		}
	}
	if !compileOnly {
		return ""
	}
	return file
}

// linked is what a link call (no -c) writes with -o: a program, unless it
// is a shared library or an object.
func linked(argv []string) string {
	for i := 1; i < len(argv); i++ {
		if argv[i] == "-c" || argv[i] == "-shared" || argv[i] == "-E" || argv[i] == "-S" || argv[i] == "-M" || argv[i] == "-MM" {
			return ""
		}
	}
	for i := 1; i+1 < len(argv); i++ {
		if argv[i] == "-o" {
			out := argv[i+1]
			switch strings.ToLower(filepath.Ext(out)) {
			case ".o", ".obj", ".so", ".dylib", ".dll", ".a", ".lib":
				return ""
			}
			return out
		}
	}
	return ""
}

func abs(dir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}

// Commands are the dry run's compiler calls, as make would run them.
func (Provider) Commands(_ context.Context, ws *model.Workspace, _ provider.Options) ([]model.Command, error) {
	if cache, ok := ws.Cache.(*loaded); ok {
		return cache.commands, nil
	}
	return nil, nil
}

// Build runs make: its default goal, or a target; -B to rebuild; the clean
// target to clean.
func (Provider) Build(ws *model.Workspace, o provider.Options, verb, target string) (model.Exec, error) {
	bin := toolchain.Make(o.Settings.Raw["makePath"])
	if bin == "" {
		return model.Exec{}, errors.New("make was not found: install it, or set Make's path in Settings")
	}
	args := settings.List(o.Settings.Raw["makeArgs"])
	switch verb {
	case provider.VerbBuild:
	case provider.VerbRebuild:
		args = append(args, "-B")
	case provider.VerbClean:
		return model.Exec{Program: bin, Args: append(args, "clean"), Dir: ws.Root, Parser: "gcc"}, nil
	default:
		return model.Exec{}, fmt.Errorf("%w: %s", provider.ErrUnsupported, verb)
	}
	// A target here is a program the dry run saw: make knows it by its
	// path from the Makefile's folder.
	for _, t := range ws.Targets {
		if t.ID == target {
			if rel, err := filepath.Rel(ws.Root, t.Artifact); err == nil && !strings.HasPrefix(rel, "..") {
				args = append(args, filepath.ToSlash(rel))
			}
		}
	}
	return model.Exec{Program: bin, Args: args, Dir: ws.Root, Parser: "gcc"}, nil
}
