package loose

import (
	"encoding/json"
	"errors"
	"fmt"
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

type Header struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	Type   string `json:"type"`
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
