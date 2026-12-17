package msbuild

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/toolchain"
)

// Provider opens Visual Studio solutions and C++ projects.
type Provider struct{}

func (Provider) ID() string { return "msbuild" }

// Detect: a solution of C++ projects is the strongest sign a folder has;
// a lone .vcxproj nearly as strong.
func (Provider) Detect(root string) int {
	if len(Find(root)) > 0 {
		return 40
	}
	if m, _ := filepath.Glob(filepath.Join(root, "*.vcxproj")); len(m) > 0 {
		return 35
	}
	return 0
}

// loaded is what Load keeps for Commands and Build.
type loaded struct {
	solution string // the .sln, or the lone .vcxproj
	projects []*Project
	// within maps a project's name, lower case, to its solution folders
	// and name, Engine\UE5: MSBuild names a solution's target for a
	// project in a folder by that path.
	within map[string]string

	mu       sync.Mutex
	deferred map[string]*deferred // by lower-case path: Unreal's engine
}

func (Provider) Load(_ context.Context, root string, o provider.Options) (*model.Workspace, error) {
	path := pick(root, o.Settings.Solution)
	if path == "" {
		return nil, fmt.Errorf("no Visual Studio solution or C++ project in %s", root)
	}
	ws := &model.Workspace{System: "msbuild", Root: root, State: "ready"}
	cache := &loaded{solution: path, deferred: map[string]*deferred{}}
	ws.Cache = cache
	var sln *Solution
	if strings.EqualFold(filepath.Ext(path), ".sln") {
		s, err := ReadSolution(path)
		if err != nil {
			return nil, err
		}
		sln = s
		cache.within = map[string]string{}
		for _, e := range sln.Projects() {
			cache.within[strings.ToLower(e.Name)] = sln.Within(e)
		}
	} else {
		name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		sln = &Solution{Path: path, Name: name, Entries: []*Entry{{Name: name, Path: path, GUID: "PROJECT", Type: VCType, Configs: map[string]ProjectConfig{}}}}
		if p, err := LoadProject(path, Global{}); err == nil {
			sln.Configurations = p.Configurations
		}
	}
	ws.Name = sln.Name
	for _, c := range sln.Configurations {
		name, platform, _ := strings.Cut(c, "|")
		ws.Configurations = append(ws.Configurations, model.Configuration{Name: name, Platform: platform})
	}
	ws.Active = provider.Active(ws.Configurations, o.Settings)
	solutionPath := ""
	if sln.Path != path || strings.EqualFold(filepath.Ext(path), ".sln") {
		solutionPath = sln.Path
	}

	byGUID := map[string]*Project{}
	isUnreal := unreal(sln)
	for _, e := range sln.Projects() {
		pc := sln.ProjectConfig(e, ws.Active.Label())
		if isUnreal && engine(sln, e) {
			cache.deferred[strings.ToLower(e.Path)] = &deferred{path: e.Path, configuration: pc.Configuration, solution: solutionPath}
			continue
		}
		p, err := LoadProject(e.Path, Global{Configuration: pc.Configuration, SolutionPath: solutionPath})
		if err != nil {
			ws.Problems = append(ws.Problems, err.Error())
			continue
		}
		ws.Problems = append(ws.Problems, p.Problems...)
		byGUID[e.GUID] = p
		cache.projects = append(cache.projects, p)
		if t := target(p); t != nil {
			ws.Targets = append(ws.Targets, *t)
		}
	}
	ws.Startup = provider.Startup(ws.Targets, o.Settings)
	ws.Solution = &model.Solution{Path: sln.Path, Name: sln.Name}
	for _, e := range sln.Top() {
		ws.Solution.Items = append(ws.Solution.Items, item(sln, e, byGUID, cache.deferred, ws.Active.Label()))
	}
	return ws, nil
}

// pick is the solution to open: the setting's, else the best one at the
// top of root, else a lone project there.
func pick(root, setting string) string {
	if setting != "" {
		if !filepath.IsAbs(setting) {
			setting = filepath.Join(root, native(setting))
		}
		if _, err := os.Stat(setting); err == nil {
			return setting
		}
	}
	if found := Find(root); len(found) > 0 {
		return found[0]
	}
	projects, _ := filepath.Glob(filepath.Join(root, "*.vcxproj"))
	sort.Strings(projects)
	if len(projects) > 0 {
		return projects[0]
	}
	return ""
}

// solutionTarget is a solution's MSBuild target for one project: its
// solution folders and name, Engine\UE5, dots and spaces as underscores,
// then the verb unless it is Build. A project in a folder named alone is
// no target of the solution, and MSBuild asks every project for it.
func solutionTarget(within map[string]string, project, verb string) string {
	name := project
	if w, ok := within[strings.ToLower(project)]; ok && w != "" {
		name = w
	}
	name = strings.NewReplacer(".", "_", " ", "_").Replace(name)
	if verb == "Build" {
		return name
	}
	return name + ":" + verb
}

func target(p *Project) *model.Target {
	artifact := p.TargetPath()
	runnable := strings.EqualFold(p.Type(), "Application") ||
		(p.NMake() && artifact != "" && (filepath.Ext(artifact) == ".exe" || filepath.Ext(artifact) == ""))
	if !runnable && !strings.EqualFold(p.Type(), "DynamicLibrary") && !strings.EqualFold(p.Type(), "StaticLibrary") {
		return nil
	}
	dir := p.Dir
	if d := p.Prop("LocalDebuggerWorkingDirectory"); d != "" {
		dir = p.abs(d)
	}
	t := &model.Target{ID: p.Name, Name: p.Name, Artifact: artifact, Dir: dir, Runnable: runnable}
	if args := strings.TrimSpace(p.Prop("LocalDebuggerCommandArguments")); args != "" {
		t.Args = compdb.SplitCommand(args)
	}
	return t
}

// item is a solution entry as the Solution Explorer shows it.
func item(s *Solution, e *Entry, byGUID map[string]*Project, later map[string]*deferred, config string) *model.Item {
	if e.Folder {
		it := &model.Item{Kind: model.KindFolder, Name: e.Name}
		for _, c := range sorted(e.Children) {
			it.Children = append(it.Children, item(s, c, byGUID, later, config))
		}
		for _, f := range e.Files {
			it.Children = append(it.Children, &model.Item{Kind: model.KindFile, Name: filepath.Base(f), Path: f})
		}
		return it
	}
	it := &model.Item{Kind: model.KindProject, Name: e.Name, Path: e.Path}
	if !e.IsVC() {
		it.Error = "not a C++ project"
		return it
	}
	if later[strings.ToLower(e.Path)] != nil {
		it.Deferred = true
		it.Project = &model.ProjectInfo{Type: "Makefile", Built: s.ProjectConfig(e, config).Build}
		return it
	}
	p := byGUID[e.GUID]
	if p == nil {
		it.Error = "could not be read"
		return it
	}
	it.Project = info(p, s.ProjectConfig(e, config).Build)
	it.Children = files(p)
	return it
}

func info(p *Project, built bool) *model.ProjectInfo {
	in := &model.ProjectInfo{ID: p.Name, Type: p.Type(), Toolset: p.Prop("PlatformToolset"), Output: p.TargetPath(), Built: built}
	if units := p.Units(false); len(units) > 0 {
		in.Standard, in.Defines, in.IncludeDirs = units[0].Standard, units[0].Defines, units[0].Includes
	}
	for _, it := range p.Items {
		if strings.EqualFold(it.Type, "ProjectReference") {
			in.References = append(in.References, strings.TrimSuffix(filepath.Base(it.Path), filepath.Ext(it.Path)))
		}
	}
	return in
}

// files are a project's items under their filters, as Visual Studio shows
// them, or under their folders when the project has no .filters file.
func files(p *Project) []*model.Item {
	root := &model.Item{}
	folders := map[string]*model.Item{"": root}
	var folder func(path string) *model.Item
	folder = func(path string) *model.Item {
		if f, ok := folders[strings.ToLower(path)]; ok {
			return f
		}
		parent, name := "", path
		if i := strings.LastIndexAny(path, `\/`); i >= 0 {
			parent, name = path[:i], path[i+1:]
		}
		f := &model.Item{Kind: model.KindFilter, Name: name}
		folders[strings.ToLower(path)] = f
		up := folder(parent)
		up.Children = append(up.Children, f)
		return f
	}
	hasFilters := false
	for _, it := range p.Items {
		if it.Filter != "" {
			hasFilters = true
			break
		}
	}
	for _, it := range p.Items {
		switch strings.ToLower(it.Type) {
		case "projectreference", "projectconfiguration", "filter", "reference":
			continue
		}
		where := it.Filter
		if !hasFilters {
			if rel, err := filepath.Rel(p.Dir, filepath.Dir(it.Path)); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
				where = filepath.ToSlash(rel)
			} else if strings.HasPrefix(rel, "..") {
				where = "External"
			}
		}
		f := folder(where)
		f.Children = append(f.Children, &model.Item{Kind: model.KindFile, Name: filepath.Base(it.Path), Path: it.Path})
	}
	sortTree(root.Children)
	return root.Children
}

func sortTree(items []*model.Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if (items[i].Kind == model.KindFilter) != (items[j].Kind == model.KindFilter) {
			return items[i].Kind == model.KindFilter
		}
		return strings.ToLower(items[i].Name) < strings.ToLower(items[j].Name)
	})
	for _, it := range items {
		sortTree(it.Children)
	}
}

// Commands are every C++ project's sources in the active configuration.
// On Windows they are clang-cl commands, which find MSVC's headers and the
// Windows SDK themselves; elsewhere they are clang's, for code that builds
// on both.
func (Provider) Commands(_ context.Context, ws *model.Workspace, _ provider.Options) ([]model.Command, error) {
	cache, _ := ws.Cache.(*loaded)
	if cache == nil {
		return nil, nil
	}
	msvc := runtime.GOOS == "windows"
	style := compdb.GNU
	if msvc {
		style = compdb.MSVC
	}
	var out []model.Command
	for _, p := range cache.projects {
		for _, u := range p.Units(msvc) {
			out = append(out, compdb.Render(u, style, ""))
		}
	}
	return out, nil
}

// Build runs MSBuild on the solution, or on one project's target in it.
func (Provider) Build(ws *model.Workspace, o provider.Options, verb, target string) (model.Exec, error) {
	cache, _ := ws.Cache.(*loaded)
	if cache == nil {
		return model.Exec{}, fmt.Errorf("the solution is not loaded")
	}
	if verb == provider.VerbConfigure {
		return model.Exec{}, provider.ErrUnsupported
	}
	if runtime.GOOS != "windows" {
		return model.Exec{}, fmt.Errorf("%w: Visual Studio projects build with MSBuild on Windows; IntelliSense works here, building does not", provider.ErrUnsupported)
	}
	msbuild := toolchain.MSBuild(o.Settings.MSBuildPath)
	if msbuild == "" {
		return model.Exec{}, fmt.Errorf("MSBuild was not found: install Visual Studio or its Build Tools with the C++ workload, or set the MSBuild path in Settings")
	}
	t := map[string]string{provider.VerbBuild: "Build", provider.VerbRebuild: "Rebuild", provider.VerbClean: "Clean"}[verb]
	if t == "" {
		return model.Exec{}, fmt.Errorf("%w: %s", provider.ErrUnsupported, verb)
	}
	if target != "" && strings.EqualFold(filepath.Ext(cache.solution), ".sln") {
		t = solutionTarget(cache.within, target, t)
	}
	args := []string{cache.solution, "/t:" + t, "/p:Configuration=" + ws.Active.Name, "/m", "/nologo", "/v:minimal"}
	if ws.Active.Platform != "" {
		args = append(args, "/p:Platform="+ws.Active.Platform)
	}
	return model.Exec{Program: msbuild, Args: args, Dir: filepath.Dir(cache.solution), Parser: "msvc"}, nil
}
