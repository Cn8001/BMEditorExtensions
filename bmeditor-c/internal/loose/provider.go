package loose

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
)

// Provider is a folder with no build system: its sources compile in one
// call of the compiler the settings name, as the C extension always did.
type Provider struct{}

func (Provider) ID() string { return "loose" }

// Detect fits any folder with C or C++ sources, weakly, so a build system
// wins; a .bmeditor-c.json says this is a loose project.
func (Provider) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, configName)); err == nil {
		return 15
	}
	if len(sourceFiles(root)) > 0 {
		return 10
	}
	return 0
}

func (Provider) Load(_ context.Context, root string, o provider.Options) (*model.Workspace, error) {
	cfg, err := Load(root)
	if err != nil {
		return nil, err
	}
	cfg = ApplySettings(cfg, o.Settings.Raw)
	if err := validate(root, cfg); err != nil {
		return nil, err
	}
	name := filepath.Base(filepath.Clean(root))
	output := filepath.Join(root, filepath.FromSlash(cfg.Output))
	ws := &model.Workspace{System: "loose", Root: root, Name: name, State: "ready", Cache: cfg}
	ws.Targets = []model.Target{{ID: name, Name: name, Artifact: output + exeSuffix(), Dir: root, Runnable: true}}
	ws.Startup = name
	info := &model.ProjectInfo{ID: name, Type: "Application", Output: output + exeSuffix(), Built: true}
	info.IncludeDirs = cfg.IncludeDirs
	files, empty := model.Scan(root, 20000)
	project := &model.Item{Kind: model.KindProject, Name: name, Path: root, Dir: root, Project: info, Children: model.FileTree(root, files, empty...)}
	ws.Solution = &model.Solution{Name: name, Items: []*model.Item{project}}
	return ws, nil
}

// Commands are each source's call of the configured compiler: the C++ one
// for C++ sources. A folder of C alone has its headers read as C.
func (Provider) Commands(_ context.Context, ws *model.Workspace, _ provider.Options) ([]model.Command, error) {
	cfg, ok := ws.Cache.(Config)
	if !ok {
		return nil, nil
	}
	sources := sourceFiles(ws.Root)
	cOnly := true
	for _, s := range sources {
		if lang(s) == model.Cpp {
			cOnly = false
		}
	}
	var out []model.Command
	unit := func(file string, l model.Lang, header bool) model.Unit {
		u := model.Unit{File: file, Dir: ws.Root, Lang: l, Header: header, Extra: cfg.CompilerArgs, Compiler: cfg.Compiler}
		if l == model.Cpp {
			u.Compiler = CppCompiler(cfg.Compiler)
		}
		for _, d := range cfg.IncludeDirs {
			u.Includes = append(u.Includes, resolve(ws.Root, d))
		}
		// The compiler's own folders are clangd's to ask it for
		// (--query-driver), per language: given here as C's they came
		// before C++'s library, and <cstdlib> found no <stdlib.h>.
		if cfg.Freestanding {
			u.Extra = append([]string{"-ffreestanding", "-nostdlibinc"}, u.Extra...)
		}
		return u
	}
	for _, s := range sources {
		out = append(out, compdb.Render(unit(s, lang(s), false), compdb.GNU, ""))
	}
	if cOnly {
		for _, h := range headerFiles(ws.Root) {
			out = append(out, compdb.Render(unit(h, model.C, true), compdb.GNU, ""))
		}
	}
	return out, nil
}

// Build compiles every source in one call: with the C++ compiler when there
// are C++ sources, C files then marked as C.
func (Provider) Build(ws *model.Workspace, _ provider.Options, verb, _ string) (model.Exec, error) {
	cfg, ok := ws.Cache.(Config)
	if !ok {
		return model.Exec{}, fmt.Errorf("the folder is not loaded")
	}
	if verb != provider.VerbBuild && verb != provider.VerbRebuild {
		return model.Exec{}, fmt.Errorf("%w: %s for a folder without a build system", provider.ErrUnsupported, verb)
	}
	sources := sourceFiles(ws.Root)
	if len(sources) == 0 {
		return model.Exec{}, fmt.Errorf("no C or C++ sources in %s", ws.Root)
	}
	compiler := cfg.Compiler
	cpp := false
	for _, s := range sources {
		if lang(s) == model.Cpp {
			cpp = true
		}
	}
	if cpp {
		compiler = CppCompiler(cfg.Compiler)
	}
	output := filepath.Join(ws.Root, filepath.FromSlash(cfg.Output))
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return model.Exec{}, err
	}
	args := []string{"-o", output}
	for _, d := range cfg.IncludeDirs {
		args = append(args, "-I", resolve(ws.Root, d))
	}
	args = append(args, cfg.CompilerArgs...)
	for _, s := range sources {
		if cpp && lang(s) == model.C {
			args = append(args, "-x", "c", s, "-x", "none")
		} else {
			args = append(args, s)
		}
	}
	for _, d := range cfg.LinkDirs {
		args = append(args, "-L", resolve(ws.Root, d))
	}
	args = append(args, cfg.LinkerArgs...)
	for _, lib := range cfg.Libraries {
		args = append(args, "-l"+strings.TrimPrefix(lib, "-l"))
	}
	return model.Exec{Program: compiler, Args: args, Dir: ws.Root, Parser: "gcc"}, nil
}

// CppCompiler is the C++ compiler of a C one's family: gcc's g++, clang's
// clang++, a cross gcc's g++.
func CppCompiler(c string) string {
	dir, base := filepath.Split(c)
	ext := filepath.Ext(base)
	if ext != ".exe" {
		ext = ""
	}
	name := strings.TrimSuffix(base, ext)
	switch {
	case strings.HasSuffix(name, "clang"):
		name += "++"
	case strings.HasSuffix(name, "gcc"):
		name = strings.TrimSuffix(name, "gcc") + "g++"
	case name == "cc":
		name = "c++"
	}
	return dir + name + ext
}

func lang(path string) model.Lang {
	if strings.EqualFold(filepath.Ext(path), ".c") {
		return model.C
	}
	return model.Cpp
}

var sourceExts = map[string]bool{".c": true, ".cc": true, ".cpp": true, ".cxx": true, ".c++": true}

func sourceFiles(root string) []string {
	var out []string
	for _, f := range model.Sources(root, 0) {
		if sourceExts[strings.ToLower(filepath.Ext(f))] {
			out = append(out, f)
		}
	}
	return out
}

func headerFiles(root string) []string {
	var out []string
	for _, f := range model.Sources(root, 0) {
		if strings.EqualFold(filepath.Ext(f), ".h") {
			out = append(out, f)
		}
	}
	return out
}

func exeSuffix() string {
	if filepath.Separator == '\\' {
		return ".exe"
	}
	return ""
}
