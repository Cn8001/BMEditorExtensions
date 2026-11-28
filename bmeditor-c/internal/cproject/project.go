package cproject

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const configName = ".bmeditor-c.json"

type Config struct {
	Compiler     string   `json:"compiler"`
	Freestanding bool     `json:"freestanding"`
	IncludeDirs  []string `json:"includeDirs"`
	LinkDirs     []string `json:"linkDirs"`
	Libraries    []string `json:"libraries"`
	CompilerArgs []string `json:"compilerArgs"`
	LinkerArgs   []string `json:"linkerArgs"`
	Output       string   `json:"output"`
}

type Entry struct {
	Name  string  `json:"name"`
	Path  string  `json:"path"`
	Dir   bool    `json:"dir"`
	Files []Entry `json:"files,omitempty"`
}

type Workspace struct {
	Name      string        `json:"name"`
	Root      string        `json:"root"`
	Config    Config        `json:"config"`
	Toolchain ToolchainInfo `json:"toolchain"`
	Entries   []Entry       `json:"entries"`
}

type ToolchainInfo struct {
	Executable  string   `json:"executable"`
	IncludeDirs []string `json:"includeDirs"`
	LibraryDirs []string `json:"libraryDirs"`
	Error       string   `json:"error,omitempty"`
}

type Header struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Type   string `json:"type"`
}

type BuildResult struct {
	Command string `json:"command"`
	Output  string `json:"output"`
}

type RunResult struct {
	Build   BuildResult `json:"build"`
	Command string      `json:"command"`
	Output  string      `json:"output"`
}

func Defaults() Config {
	return Config{Compiler: "gcc", Output: "build/app"}
}

func Load(root string) (Config, error) {
	cfg := Defaults()
	data, err := os.ReadFile(filepath.Join(root, configName))
	if errors.Is(err, os.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read %s: %w", configName, err)
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse %s: %w", configName, err)
	}
	cfg = normalized(cfg)
	if err := validate(root, cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func ApplySettings(cfg Config, settings map[string]string) Config {
	if value, ok := settings["compiler"]; ok {
		cfg.Compiler = value
	}
	if value, ok := settings["freestanding"]; ok {
		cfg.Freestanding = value == "true"
	}
	if value, ok := settings["includeDirs"]; ok {
		cfg.IncludeDirs = lines(value)
	}
	if value, ok := settings["linkDirs"]; ok {
		cfg.LinkDirs = lines(value)
	}
	if value, ok := settings["libraries"]; ok {
		cfg.Libraries = lines(value)
	}
	if value, ok := settings["compilerArgs"]; ok {
		cfg.CompilerArgs = lines(value)
	}
	if value, ok := settings["linkerArgs"]; ok {
		cfg.LinkerArgs = lines(value)
	}
	if value, ok := settings["output"]; ok {
		cfg.Output = value
	}
	return normalized(cfg)
}

func lines(value string) []string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	values := strings.FieldsFunc(value, func(r rune) bool {
		return r == '\n' || r == ',' || r == ';'
	})
	return clean(values)
}

func Save(root string, cfg Config) error {
	cfg = normalized(cfg)
	if err := validate(root, cfg); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(filepath.Join(root, configName), data, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", configName, err)
	}
	return nil
}

func normalized(cfg Config) Config {
	defaults := Defaults()
	if strings.TrimSpace(cfg.Compiler) == "" {
		cfg.Compiler = defaults.Compiler
	}
	if strings.TrimSpace(cfg.Output) == "" {
		cfg.Output = defaults.Output
	}
	cfg.IncludeDirs = clean(cfg.IncludeDirs)
	cfg.LinkDirs = clean(cfg.LinkDirs)
	cfg.Libraries = clean(cfg.Libraries)
	cfg.CompilerArgs = clean(cfg.CompilerArgs)
	cfg.LinkerArgs = clean(cfg.LinkerArgs)
	return cfg
}

func clean(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func validate(root string, cfg Config) error {
	if strings.TrimSpace(cfg.Compiler) == "" {
		return errors.New("compiler cannot be empty")
	}
	if filepath.IsAbs(cfg.Output) {
		return errors.New("output must be a path inside the project")
	}
	out := filepath.Clean(filepath.Join(root, filepath.FromSlash(cfg.Output)))
	rel, err := filepath.Rel(root, out)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("output must be a path inside the project")
	}
	return nil
}

func Open(root string) (Workspace, error) {
	return OpenWithSettings(root, nil)
}

func OpenWithSettings(root string, settings map[string]string) (Workspace, error) {
	cfg, err := Load(root)
	if err != nil {
		return Workspace{}, err
	}
	cfg = ApplySettings(cfg, settings)
	if err := validate(root, cfg); err != nil {
		return Workspace{}, err
	}
	entries, err := tree(root)
	if err != nil {
		return Workspace{}, err
	}
	return Workspace{
		Name:      filepath.Base(filepath.Clean(root)),
		Root:      root,
		Config:    cfg,
		Toolchain: InspectCompiler(cfg.Compiler),
		Entries:   entries,
	}, nil
}

func tree(root string) ([]Entry, error) {
	var walk func(string) ([]Entry, error)
	walk = func(dir string) ([]Entry, error) {
		items, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		entries := make([]Entry, 0, len(items))
		for _, item := range items {
			name := item.Name()
			if item.IsDir() {
				if ignoredDir(name) {
					continue
				}
				children, err := walk(filepath.Join(dir, name))
				if err != nil {
					return nil, err
				}
				if len(children) > 0 {
					rel, _ := filepath.Rel(root, filepath.Join(dir, name))
					entries = append(entries, Entry{Name: name, Path: filepath.ToSlash(rel), Dir: true, Files: children})
				}
				continue
			}
			if !projectFile(name) {
				continue
			}
			rel, _ := filepath.Rel(root, filepath.Join(dir, name))
			entries = append(entries, Entry{Name: name, Path: filepath.ToSlash(rel)})
		}
		return entries, nil
	}
	return walk(root)
}

func ignoredDir(name string) bool {
	switch strings.ToLower(name) {
	case ".git", ".bmeditor", "build", "dist", "node_modules", "target":
		return true
	default:
		return strings.HasPrefix(name, ".")
	}
}

func projectFile(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".c" || ext == ".h" || ext == ".inc" || name == "Makefile" || name == "CMakeLists.txt" || name == configName
}

func Sources(root string) ([]string, error) {
	var sources []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() && path != root && ignoredDir(entry.Name()) {
			return filepath.SkipDir
		}
		if !entry.IsDir() && strings.EqualFold(filepath.Ext(path), ".c") {
			sources = append(sources, path)
		}
		return nil
	})
	sort.Strings(sources)
	return sources, err
}

func Build(ctx context.Context, root string, cfg Config) (BuildResult, error) {
	cfg = normalized(cfg)
	if err := validate(root, cfg); err != nil {
		return BuildResult{}, err
	}
	sources, err := Sources(root)
	if err != nil {
		return BuildResult{}, fmt.Errorf("scan C sources: %w", err)
	}
	if len(sources) == 0 {
		return BuildResult{}, errors.New("no .c source files found in the project")
	}
	output := filepath.Join(root, filepath.FromSlash(cfg.Output))
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return BuildResult{}, fmt.Errorf("create build folder: %w", err)
	}

	args := []string{"-o", output}
	for _, dir := range cfg.IncludeDirs {
		args = append(args, "-I", resolve(root, dir))
	}
	args = append(args, cfg.CompilerArgs...)
	args = append(args, sources...)
	for _, dir := range cfg.LinkDirs {
		args = append(args, "-L", resolve(root, dir))
	}
	args = append(args, cfg.LinkerArgs...)
	for _, lib := range cfg.Libraries {
		args = append(args, "-l"+strings.TrimPrefix(lib, "-l"))
	}

	cmd := exec.CommandContext(ctx, cfg.Compiler, args...)
	cmd.Dir = root
	out, runErr := cmd.CombinedOutput()
	result := BuildResult{Command: strings.Join(append([]string{cfg.Compiler}, args...), " "), Output: string(out)}
	if runErr != nil {
		return result, fmt.Errorf("C build failed: %w", runErr)
	}
	return result, nil
}

func Run(ctx context.Context, root string, cfg Config) (RunResult, error) {
	build, err := Build(ctx, root, cfg)
	result := RunResult{Build: build}
	if err != nil {
		return result, err
	}
	executable := filepath.Join(root, filepath.FromSlash(cfg.Output))
	cmd := exec.CommandContext(ctx, executable)
	cmd.Dir = root
	output, runErr := cmd.CombinedOutput()
	result.Command = executable
	result.Output = string(output)
	if runErr != nil {
		return result, fmt.Errorf("run C program: %w", runErr)
	}
	return result, nil
}

func resolve(root, dir string) string {
	if filepath.IsAbs(dir) {
		return filepath.Clean(dir)
	}
	return filepath.Join(root, filepath.FromSlash(dir))
}

var includeCache = struct {
	sync.Mutex
	entries map[string]cachedDirs
}{entries: map[string]cachedDirs{}}

type cachedDirs struct {
	includes  []string
	libraries []string
	at        time.Time
}

func CompilerIncludes(compiler string) []string {
	includeCache.Lock()
	if cached, ok := includeCache.entries[compiler]; ok && time.Since(cached.at) < 10*time.Minute {
		includeCache.Unlock()
		return append([]string(nil), cached.includes...)
	}
	includeCache.Unlock()
	includes, _, _ := inspectSearchDirs(compiler)
	return includes
}

func InspectCompiler(compiler string) ToolchainInfo {
	path, err := exec.LookPath(compiler)
	if err != nil {
		return ToolchainInfo{Executable: compiler, Error: fmt.Sprintf("cannot find compiler %q on PATH", compiler)}
	}
	includes, libraries, err := inspectSearchDirs(path)
	info := ToolchainInfo{Executable: path, IncludeDirs: includes, LibraryDirs: libraries}
	if err != nil {
		info.Error = err.Error()
	}
	return info
}

func inspectSearchDirs(compiler string) ([]string, []string, error) {
	includeCmd := exec.Command(compiler, "-E", "-x", "c", "-", "-v")
	includeCmd.Stdin = strings.NewReader("")
	includeOutput, includeErr := includeCmd.CombinedOutput()
	var dirs []string
	inside := false
	for _, line := range strings.Split(string(includeOutput), "\n") {
		line = strings.TrimSpace(line)
		if strings.Contains(line, "search starts here:") {
			inside = true
			continue
		}
		if strings.Contains(line, "End of search list.") {
			inside = false
		}
		if inside && line != "" {
			line = strings.TrimSuffix(line, " (framework directory)")
			dirs = append(dirs, line)
		}
	}
	libraryCmd := exec.Command(compiler, "-print-search-dirs")
	libraryOutput, libraryErr := libraryCmd.CombinedOutput()
	var libraries []string
	for _, line := range strings.Split(string(libraryOutput), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "libraries: =") {
			continue
		}
		for _, path := range filepath.SplitList(strings.TrimPrefix(line, "libraries: =")) {
			path = strings.TrimSpace(path)
			if path != "" {
				libraries = append(libraries, path)
			}
		}
	}
	var err error
	if includeErr != nil {
		err = fmt.Errorf("%s -E -x c - -v: %w", compiler, includeErr)
	} else if libraryErr != nil {
		err = fmt.Errorf("%s -print-search-dirs: %w", compiler, libraryErr)
	}
	includeCache.Lock()
	includeCache.entries[compiler] = cachedDirs{
		includes:  append([]string(nil), dirs...),
		libraries: append([]string(nil), libraries...),
		at:        time.Now(),
	}
	includeCache.Unlock()
	return dirs, libraries, err
}

var standardHeaders = strings.Fields(
	"assert.h complex.h ctype.h errno.h fenv.h float.h inttypes.h iso646.h limits.h locale.h math.h setjmp.h signal.h stdalign.h stdarg.h stdatomic.h stdbool.h stddef.h stdint.h stdio.h stdlib.h stdnoreturn.h string.h tgmath.h time.h uchar.h wchar.h wctype.h",
)

func Headers(root string, cfg Config, currentFile, prefix string, angled bool) []Header {
	cfg = normalized(cfg)
	freestanding := cfg.Freestanding
	for _, arg := range cfg.CompilerArgs {
		switch strings.TrimSpace(arg) {
		case "-ffreestanding", "-fno-hosted", "-nostdlib", "-nodefaultlibs":
			freestanding = true
		}
	}
	parts := strings.Split(prefix, "/")
	dirPart, basePart := "", parts[len(parts)-1]
	if len(parts) > 1 {
		dirPart = strings.Join(parts[:len(parts)-1], "/")
	}
	var result []Header
	seen := map[string]bool{}
	add := func(h Header) {
		if strings.HasPrefix(strings.ToLower(h.Label), strings.ToLower(basePart)) && !seen[h.Label] {
			seen[h.Label] = true
			result = append(result, h)
		}
	}
	if dirPart == "" && !freestanding {
		for _, name := range standardHeaders {
			add(Header{Label: name, Detail: "C standard header", Type: "text"})
		}
	}

	dirs := make([]string, 0, len(cfg.IncludeDirs)+len(cfg.LinkDirs)+8)
	if !angled && currentFile != "" {
		dirs = append(dirs, filepath.Dir(currentFile))
	}
	for _, dir := range cfg.IncludeDirs {
		dirs = append(dirs, resolve(root, dir))
	}
	dirs = append(dirs, CompilerIncludes(cfg.Compiler)...)
	for _, dir := range dirs {
		candidateDir := filepath.Join(dir, filepath.FromSlash(dirPart))
		items, err := os.ReadDir(candidateDir)
		if err != nil {
			continue
		}
		for _, item := range items {
			name := item.Name()
			if item.IsDir() {
				add(Header{Label: name + "/", Detail: "Header folder", Type: "directory"})
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if ext == ".h" || ext == ".inc" || ext == ".def" {
				add(Header{Label: name, Detail: "Header file", Type: "file"})
			}
		}
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Label < result[j].Label })
	return result
}
