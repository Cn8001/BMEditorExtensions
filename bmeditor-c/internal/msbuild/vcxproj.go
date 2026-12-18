package msbuild

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Project is a .vcxproj as MSBuild would see it in one configuration.
type Project struct {
	Path string
	Dir  string
	Name string
	// Configuration is the one it was read in, Debug|x64.
	Configuration string
	// Configurations are the ones it declares (ProjectConfiguration).
	Configurations []string
	Props          props
	// defs are the item definitions: item type, then metadata, both lower
	// case.
	defs  map[string]map[string]string
	Items []*Item
	// Filters are the filters the .filters file declares, A\B, with files
	// or without.
	Filters []string
	// Problems are imports that could not be read.
	Problems []string
}

// Item is one item of the project: a source file, a header, a reference.
type Item struct {
	Type    string // ClCompile, ClInclude, None, ProjectReference...
	Include string // as the project writes it
	Path    string // absolute
	meta    map[string]string
	Filter  string // its Visual Studio filter, A\B, from the .filters file
}

// Meta is an item's metadata, after its item definition's.
func (it *Item) Meta(name string) string { return it.meta[strings.ToLower(name)] }

// Prop is a property's value.
func (p *Project) Prop(name string) string { return p.Props.get(name) }

// Type is the project's ConfigurationType: Application, StaticLibrary,
// DynamicLibrary, Utility or Makefile (NMake, as Unreal's are).
func (p *Project) Type() string {
	if t := p.Prop("ConfigurationType"); t != "" {
		return t
	}
	return "Application"
}

// NMake is whether the project builds with its own command lines.
func (p *Project) NMake() bool { return strings.EqualFold(p.Type(), "Makefile") }

// TargetPath is the program or library the project builds.
func (p *Project) TargetPath() string {
	if p.NMake() {
		if out := p.Prop("NMakeOutput"); out != "" {
			return p.abs(out)
		}
	}
	if out := p.Prop("TargetPath"); out != "" {
		return p.abs(out)
	}
	return p.abs(p.Prop("OutDir") + p.Prop("TargetName") + p.Prop("TargetExt"))
}

// abs is a path the project writes, relative to its folder.
func (p *Project) abs(path string) string {
	path = native(strings.TrimSpace(path))
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) && !windowsAbs(path) {
		path = filepath.Join(p.Dir, path)
	}
	return filepath.Clean(path)
}

// windowsAbs is a Windows path with a drive, which filepath.IsAbs does not
// know away from Windows.
func windowsAbs(p string) bool {
	return len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// Global are the properties a project is read with: what the solution
// gives, and the configuration.
type Global struct {
	Configuration string // Debug|x64
	SolutionPath  string // empty for a project opened alone
}

// LoadProject reads a project in a configuration.
func LoadProject(path string, g Global) (*Project, error) {
	root, err := readXML(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	dir := filepath.Dir(path)
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	p := &Project{Path: path, Dir: dir, Name: name, Configuration: g.Configuration, Props: props{}, defs: map[string]map[string]string{}}
	configuration, platform, _ := strings.Cut(g.Configuration, "|")
	sep := string(filepath.Separator)
	set := p.Props.set
	set("Configuration", configuration)
	set("Platform", platform)
	set("MSBuildProjectDirectory", dir)
	set("MSBuildProjectFullPath", path)
	set("MSBuildProjectFile", filepath.Base(path))
	set("MSBuildProjectName", name)
	set("MSBuildProjectExtension", filepath.Ext(path))
	set("ProjectDir", dir+sep)
	set("ProjectPath", path)
	set("ProjectFileName", filepath.Base(path))
	set("ProjectExt", filepath.Ext(path))
	set("ProjectName", name)
	if g.SolutionPath != "" {
		sd := filepath.Dir(g.SolutionPath)
		set("SolutionDir", sd+sep)
		set("SolutionPath", g.SolutionPath)
		set("SolutionName", strings.TrimSuffix(filepath.Base(g.SolutionPath), filepath.Ext(g.SolutionPath)))
		set("SolutionFileName", filepath.Base(g.SolutionPath))
		set("SolutionExt", filepath.Ext(g.SolutionPath))
	} else {
		set("SolutionDir", dir+sep)
	}

	ev := &evaluation{p: p, seen: map[string]bool{}}
	// Directory.Build.props comes in first, as Microsoft.Common.props
	// brings it in.
	if db := findUp(dir, "Directory.Build.props"); db != "" {
		ev.importFile(db)
	}
	ev.properties(root, dir)
	// The .user file holds the debugger's settings (working folder,
	// arguments); Microsoft.Cpp.targets brings it in last.
	if _, err := os.Stat(path + ".user"); err == nil {
		ev.importFile(path + ".user")
	}
	if !ev.cppProps {
		cppDefaults(p.Props)
	}
	finalDefaults(p.Props)
	for _, g := range ev.definitions {
		ev.itemDefinitions(g.n, g.dir)
	}
	for _, g := range ev.itemGroups {
		ev.items(g.n, g.dir)
	}
	sort.Strings(p.Configurations)
	p.readFilters()
	return p, nil
}

type located struct {
	n   *node
	dir string
}

// evaluation reads a project's elements in MSBuild's passes: properties
// and imports in order, then item definitions, then items.
type evaluation struct {
	p           *Project
	seen        map[string]bool
	definitions []located
	itemGroups  []located
	cppProps    bool
	depth       int
}

func (ev *evaluation) cond(n *node, dir string) bool {
	return ev.p.Props.cond(n.attr("Condition"), dir)
}

// properties runs the first pass over a file's elements.
func (ev *evaluation) properties(project *node, dir string) {
	before := ev.p.Props.get("MSBuildThisFileDirectory")
	ev.p.Props.set("MSBuildThisFileDirectory", dir+string(filepath.Separator))
	defer ev.p.Props.set("MSBuildThisFileDirectory", before)
	for _, n := range project.Children {
		switch n.Name {
		case "PropertyGroup":
			if !ev.cond(n, dir) {
				continue
			}
			for _, prop := range n.Children {
				if ev.cond(prop, dir) {
					ev.p.Props.set(prop.Name, strings.TrimSpace(ev.p.Props.expand(prop.Text, nil)))
				}
			}
		case "Import":
			ev.importNode(n, dir)
		case "ImportGroup":
			if !ev.cond(n, dir) {
				continue
			}
			for _, imp := range n.Children {
				if imp.Name == "Import" {
					ev.importNode(imp, dir)
				}
			}
		case "ItemDefinitionGroup":
			ev.definitions = append(ev.definitions, located{n, dir})
		case "ItemGroup":
			ev.itemGroups = append(ev.itemGroups, located{n, dir})
		case "Choose":
			ev.choose(n, dir)
		}
	}
}

// choose runs the first When whose condition holds, else Otherwise.
func (ev *evaluation) choose(n *node, dir string) {
	for _, c := range n.Children {
		if (c.Name == "When" && ev.cond(c, dir)) || c.Name == "Otherwise" {
			ev.properties(c, dir)
			return
		}
	}
}

// importNode follows an Import. Visual Studio's own files are not read:
// their names hook in the defaults they would set (defaults.go).
func (ev *evaluation) importNode(n *node, dir string) {
	if !ev.cond(n, dir) {
		return
	}
	path := native(strings.TrimSpace(ev.p.Props.expand(n.attr("Project"), nil)))
	switch strings.ToLower(filepath.Base(path)) {
	case "microsoft.cpp.default.props":
		cppDefaultProps(ev.p.Props)
		return
	case "microsoft.cpp.props":
		cppDefaults(ev.p.Props)
		ev.cppProps = true
		return
	}
	if path == "" || strings.ContainsAny(path, "*?") {
		return
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	if _, err := os.Stat(path); err != nil {
		return // VS's own files, or one not there: MSBuild would fail, intellisense goes on
	}
	ev.importFile(path)
}

func (ev *evaluation) importFile(path string) {
	key := strings.ToLower(filepath.Clean(path))
	if ev.seen[key] || ev.depth > 32 {
		return
	}
	ev.seen[key] = true
	root, err := readXML(path)
	if err != nil {
		ev.p.Problems = append(ev.p.Problems, fmt.Sprintf("%s: %v", path, err))
		return
	}
	ev.depth++
	ev.properties(root, filepath.Dir(path))
	ev.depth--
}

// itemDefinitions runs the second pass: metadata every item of a type
// starts with.
func (ev *evaluation) itemDefinitions(g *node, dir string) {
	if !ev.cond(g, dir) {
		return
	}
	for _, def := range g.Children {
		if !ev.cond(def, dir) {
			continue
		}
		typ := strings.ToLower(def.Name)
		m := ev.p.defs[typ]
		if m == nil {
			m = map[string]string{}
			ev.p.defs[typ] = m
		}
		for _, md := range def.Children {
			if !ev.cond(md, dir) {
				continue
			}
			key := strings.ToLower(md.Name)
			m[key] = strings.TrimSpace(ev.p.Props.expand(md.Text, func(name string) string { return m[strings.ToLower(name)] }))
		}
	}
}

// items runs the third pass.
func (ev *evaluation) items(g *node, dir string) {
	if !ev.cond(g, dir) {
		return
	}
	for _, el := range g.Children {
		if !ev.cond(el, dir) {
			continue
		}
		switch el.Name {
		case "ProjectConfiguration":
			ev.p.Configurations = append(ev.p.Configurations, el.attr("Include"))
			continue
		case "Filter":
			continue
		}
		if upd := el.attr("Update"); upd != "" {
			ev.update(el, dir, upd)
			continue
		}
		if rm := el.attr("Remove"); rm != "" {
			ev.remove(el.Name, ev.p.Props.expand(rm, nil))
			continue
		}
		include := ev.p.Props.expand(el.attr("Include"), nil)
		exclude := map[string]bool{}
		for _, x := range list(ev.p.Props.expand(el.attr("Exclude"), nil)) {
			for _, path := range ev.paths(x, dir) {
				exclude[strings.ToLower(path)] = true
			}
		}
		for _, inc := range list(include) {
			for _, path := range ev.paths(inc, dir) {
				if exclude[strings.ToLower(path)] {
					continue
				}
				it := &Item{Type: el.Name, Include: inc, Path: path, meta: map[string]string{}}
				for k, v := range ev.p.defs[strings.ToLower(el.Name)] {
					it.meta[k] = v
				}
				ev.metadata(it, el, dir)
				ev.p.Items = append(ev.p.Items, it)
			}
		}
	}
}

// metadata applies an item element's metadata, as child elements or
// attributes, to it.
func (ev *evaluation) metadata(it *Item, el *node, dir string) {
	expand := func(text string) string {
		return strings.TrimSpace(ev.p.Props.expand(text, func(name string) string { return wellKnown(it, name) }))
	}
	for k, v := range el.Attrs {
		switch k {
		case "include", "exclude", "remove", "update", "condition", "label":
			continue
		}
		it.meta[k] = expand(v)
	}
	for _, md := range el.Children {
		if ev.cond(md, dir) {
			it.meta[strings.ToLower(md.Name)] = expand(md.Text)
		}
	}
}

func (ev *evaluation) update(el *node, dir, pattern string) {
	targets := map[string]bool{}
	for _, inc := range list(ev.p.Props.expand(pattern, nil)) {
		for _, path := range ev.paths(inc, dir) {
			targets[strings.ToLower(path)] = true
		}
	}
	for _, it := range ev.p.Items {
		if strings.EqualFold(it.Type, el.Name) && targets[strings.ToLower(it.Path)] {
			ev.metadata(it, el, dir)
		}
	}
}

func (ev *evaluation) remove(typ, pattern string) {
	drop := map[string]bool{}
	for _, inc := range list(pattern) {
		for _, path := range ev.paths(inc, ev.p.Dir) {
			drop[strings.ToLower(path)] = true
		}
	}
	kept := ev.p.Items[:0]
	for _, it := range ev.p.Items {
		if !(strings.EqualFold(it.Type, typ) && drop[strings.ToLower(it.Path)]) {
			kept = append(kept, it)
		}
	}
	ev.p.Items = kept
}

// paths are the files an Include names: itself, or what its wildcards
// match.
func (ev *evaluation) paths(include, dir string) []string {
	include = native(strings.TrimSpace(include))
	if include == "" {
		return nil
	}
	if !strings.ContainsAny(include, "*?") {
		if !filepath.IsAbs(include) && !windowsAbs(include) {
			include = filepath.Join(dir, include)
		}
		return []string{filepath.Clean(include)}
	}
	return glob(dir, include)
}

// wellKnown is an item's %(Name): its own metadata, then its definition's
// (already in meta), then MSBuild's well-known names.
func wellKnown(it *Item, name string) string {
	if v, ok := it.meta[strings.ToLower(name)]; ok {
		return v
	}
	base := filepath.Base(it.Path)
	ext := filepath.Ext(base)
	switch strings.ToLower(name) {
	case "filename":
		return strings.TrimSuffix(base, ext)
	case "extension":
		return ext
	case "fullpath", "identity":
		return it.Path
	case "rootdir":
		return filepath.VolumeName(it.Path) + string(filepath.Separator)
	case "directory", "relativedir":
		return filepath.Dir(it.Path) + string(filepath.Separator)
	}
	return ""
}

// readFilters reads Project.vcxproj.filters, Visual Studio's folders for
// the Solution Explorer.
func (p *Project) readFilters() {
	root, err := readXML(p.Path + ".filters")
	if err != nil {
		return
	}
	byPath := map[string]string{}
	for _, g := range root.Children {
		if g.Name != "ItemGroup" {
			continue
		}
		for _, el := range g.Children {
			if el.Name == "Filter" {
				if name := strings.TrimSpace(el.attr("Include")); name != "" {
					p.Filters = append(p.Filters, name)
				}
				continue
			}
			for _, md := range el.Children {
				if md.Name == "Filter" {
					path := filepath.Clean(filepath.Join(p.Dir, native(el.attr("Include"))))
					byPath[strings.ToLower(path)] = strings.TrimSpace(md.Text)
				}
			}
		}
	}
	for _, it := range p.Items {
		it.Filter = byPath[strings.ToLower(it.Path)]
	}
}

// findUp is the nearest file of name in dir or a folder above it.
func findUp(dir, name string) string {
	for {
		path := filepath.Join(dir, name)
		if _, err := os.Stat(path); err == nil {
			return path
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}
