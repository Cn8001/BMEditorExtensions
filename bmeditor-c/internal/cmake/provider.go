package cmake

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/toolchain"
)

// Provider opens CMake projects.
type Provider struct{}

func (Provider) ID() string { return "cmake" }

// Detect: presets are a strong sign, a CMakeLists.txt a good one; either
// wins over a Makefile CMake may have generated in the folder.
func (Provider) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, "CMakePresets.json")); err == nil {
		return 32
	}
	if _, err := os.Stat(filepath.Join(root, "CMakeLists.txt")); err == nil {
		return 30
	}
	return 0
}

// buildTypes are the configurations of a project without presets.
var buildTypes = []string{"Debug", "Release", "RelWithDebInfo", "MinSizeRel"}

type loaded struct {
	preset *Preset // nil without presets
	build  string  // the build folder
	model  *Model  // nil until configured
}

func (Provider) Load(_ context.Context, root string, o provider.Options) (*model.Workspace, error) {
	ws := &model.Workspace{System: "cmake", Root: root, Name: filepath.Base(root), State: "ready"}
	presets := Presets(root)
	for _, p := range presets {
		ws.Configurations = append(ws.Configurations, model.Configuration{Name: p.Name})
	}
	if len(presets) == 0 {
		for _, t := range buildTypes {
			ws.Configurations = append(ws.Configurations, model.Configuration{Name: t})
		}
	}
	s := o.Settings
	if s.Preset != "" {
		s.Configuration = s.Preset
	}
	ws.Active = provider.Active(ws.Configurations, s)
	cache := &loaded{}
	ws.Cache = cache
	buildType := ws.Active.Name
	for i := range presets {
		if presets[i].Name == ws.Active.Name {
			cache.preset = &presets[i]
			buildType = presets[i].BuildType
		}
	}
	if cache.preset != nil {
		cache.build = cache.preset.BinaryDir
	} else {
		cache.build = filepath.Join(root, "build", ws.Active.Name)
	}
	m, err := ReadReply(cache.build, buildType)
	if errors.Is(err, ErrNoReply) {
		// Not configured yet: the files are shown as a folder until it is.
		ws.State = "unconfigured"
		files, empty := model.Scan(root, 20000)
		project := &model.Item{Kind: model.KindProject, Name: ws.Name, Path: filepath.Join(root, "CMakeLists.txt"), Dir: root, Children: model.FileTree(root, files, empty...)}
		ws.Solution = &model.Solution{Name: ws.Name, Items: []*model.Item{project}}
		return ws, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read CMake's reply in %s: %w", cache.build, err)
	}
	cache.model = m
	if m.Project != "" {
		ws.Name = m.Project
	}
	ws.Solution = &model.Solution{Name: ws.Name, Path: filepath.Join(root, "CMakeLists.txt")}
	for _, t := range m.Targets {
		if t.Type == "UTILITY" || t.Type == "INTERFACE_LIBRARY" {
			continue
		}
		var files []string
		for _, src := range t.Sources {
			if !src.Generated {
				files = append(files, src.Path)
			}
		}
		info := &model.ProjectInfo{ID: t.Name, Type: kind(t.Type), Built: true}
		if len(t.Artifacts) > 0 {
			info.Output = t.Artifacts[0]
		}
		for _, g := range t.Groups {
			info.Standard, info.Defines = g.Standard, g.Defines
			for _, inc := range g.Includes {
				info.IncludeDirs = append(info.IncludeDirs, inc.Path)
			}
			break
		}
		ws.Solution.Items = append(ws.Solution.Items, &model.Item{Kind: model.KindProject, Name: t.Name, Path: t.Dir, Dir: root, Project: info, Children: model.FileTree(root, files)})
		runnable := t.Type == "EXECUTABLE"
		target := model.Target{ID: t.Name, Name: t.Name, Runnable: runnable}
		if len(t.Artifacts) > 0 {
			target.Artifact = t.Artifacts[0]
			target.Dir = filepath.Dir(t.Artifacts[0])
		}
		ws.Targets = append(ws.Targets, target)
	}
	sort.SliceStable(ws.Solution.Items, func(i, j int) bool {
		return strings.ToLower(ws.Solution.Items[i].Name) < strings.ToLower(ws.Solution.Items[j].Name)
	})
	for _, name := range []string{"CMakeLists.txt", "CMakePresets.json", "CMakeUserPresets.json"} {
		if path := filepath.Join(root, name); exists(path) {
			ws.Solution.Items = append(ws.Solution.Items, &model.Item{Kind: model.KindFile, Name: name, Path: path})
		}
	}
	ws.Startup = provider.Startup(ws.Targets, o.Settings)
	return ws, nil
}

func kind(t string) string {
	switch t {
	case "EXECUTABLE":
		return "Application"
	case "STATIC_LIBRARY":
		return "StaticLibrary"
	case "SHARED_LIBRARY", "MODULE_LIBRARY":
		return "DynamicLibrary"
	}
	return "Utility"
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Commands are what CMake exported to compile_commands.json, which says it
// exactly, else what the code model's compile groups say.
func (Provider) Commands(_ context.Context, ws *model.Workspace, _ provider.Options) ([]model.Command, error) {
	cache, _ := ws.Cache.(*loaded)
	if cache == nil || cache.model == nil {
		return nil, nil
	}
	if cmds, err := compdb.Read(filepath.Join(cache.build, compdb.Name)); err == nil && len(cmds) > 0 {
		return cmds, nil
	}
	var out []model.Command
	seen := map[string]bool{}
	for _, t := range cache.model.Targets {
		for _, src := range t.Sources {
			if src.Group < 0 || src.Group >= len(t.Groups) || seen[src.Path] {
				continue
			}
			seen[src.Path] = true
			out = append(out, command(t.Groups[src.Group], cache.model, src.Path))
		}
	}
	return out, nil
}

// command is a source's call of its group's compiler.
func command(g Group, m *Model, file string) model.Command {
	c := m.Compilers[g.Language]
	msvc := c.ID == "MSVC" || c.Variant == "MSVC"
	compiler := c.Path
	if compiler == "" {
		compiler = map[string]string{"C": "cc", "CXX": "c++"}[g.Language]
	}
	args := []string{compiler}
	for _, f := range g.Fragments {
		args = append(args, compdb.SplitCommand(f)...)
	}
	for _, d := range g.Defines {
		if msvc {
			args = append(args, "/D"+d)
		} else {
			args = append(args, "-D"+d)
		}
	}
	for _, inc := range g.Includes {
		switch {
		case msvc && inc.System:
			args = append(args, "/external:I", inc.Path)
		case msvc:
			args = append(args, "/I"+inc.Path)
		case inc.System:
			args = append(args, "-isystem", inc.Path)
		default:
			args = append(args, "-I"+inc.Path)
		}
	}
	if msvc {
		args = append(args, "/c", file)
	} else {
		args = append(args, "-c", file)
	}
	return model.Command{Directory: m.Build, File: file, Arguments: args}
}

// Build configures with the preset, or the build type; builds with
// cmake --build in the build folder.
func (Provider) Build(ws *model.Workspace, o provider.Options, verb, target string) (model.Exec, error) {
	cache, _ := ws.Cache.(*loaded)
	if cache == nil {
		return model.Exec{}, errors.New("the project is not loaded")
	}
	cmake := toolchain.CMake(o.Settings.CMakePath)
	if cmake == "" {
		return model.Exec{}, errors.New("CMake was not found: install it, or set CMake's path in Settings")
	}
	if verb == provider.VerbConfigure {
		if err := WriteQuery(cache.build); err != nil {
			return model.Exec{}, err
		}
		args := []string{"-DCMAKE_EXPORT_COMPILE_COMMANDS=ON"}
		if cache.preset != nil {
			args = append([]string{"--preset", cache.preset.Name}, args...)
		} else {
			args = append([]string{"-S", ws.Root, "-B", cache.build, "-DCMAKE_BUILD_TYPE=" + ws.Active.Name}, args...)
			// A new build folder gets Ninja when it is there, as Visual
			// Studio's CMake does; one configured before keeps its own.
			if !exists(filepath.Join(cache.build, "CMakeCache.txt")) && toolchain.Ninja() != "" {
				args = append(args, "-G", "Ninja")
			}
		}
		return model.Exec{Program: cmake, Args: args, Dir: ws.Root, Parser: "cmake"}, nil
	}
	args := []string{"--build", cache.build}
	config := ws.Active.Name
	if cache.preset != nil {
		config = cache.preset.BuildType
	}
	if config != "" {
		args = append(args, "--config", config)
	}
	switch verb {
	case provider.VerbBuild:
	case provider.VerbRebuild:
		args = append(args, "--clean-first")
	case provider.VerbClean:
		target = "clean"
	default:
		return model.Exec{}, fmt.Errorf("%w: %s", provider.ErrUnsupported, verb)
	}
	if target != "" {
		args = append(args, "--target", target)
	}
	return model.Exec{Program: cmake, Args: args, Dir: ws.Root, Parser: "cmake"}, nil
}
