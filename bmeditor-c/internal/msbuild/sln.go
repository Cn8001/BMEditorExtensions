// Package msbuild reads Visual Studio solutions (.sln) and C++ projects
// (.vcxproj, .vcxproj.filters) for the Solution Explorer and the
// compilation database, and builds them with MSBuild on Windows. It reads
// project files as MSBuild would only as far as intellisense needs:
// properties, conditions, imports of the project's own property sheets,
// item definitions and items. Visual Studio's own .props and .targets are
// not read; their defaults are filled in instead (defaults.go). Unreal
// Engine's generated projects are NMake projects, which it reads too.
package msbuild

import (
	"bufio"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Type GUIDs of solution entries.
const (
	folderType = "2150E333-8FDC-42A3-9474-1A3956D46DE8"
	// VCType is a Visual C++ project; Unreal's generated ones are too.
	VCType = "8BC9CEB8-8B4A-11D0-8D11-00A0C91BC942"
)

// Solution is a .sln file as written: its entries, in the file's order,
// and its configurations.
type Solution struct {
	Path    string
	Name    string
	Entries []*Entry
	// Configurations are the solution's, Debug|x64, in the file's order.
	Configurations []string
}

// Entry is a solution folder or a project.
type Entry struct {
	Folder   bool
	Type     string // the type GUID, upper case
	Name     string
	Path     string // a project's file, absolute
	GUID     string // upper case, without braces
	Parent   string // the GUID of the folder it is in
	Files    []string
	Children []*Entry
	// Configs maps a solution configuration to the project's, and whether
	// the solution builds it there.
	Configs map[string]ProjectConfig
}

// ProjectConfig is what a project is built as in a solution configuration.
type ProjectConfig struct {
	Configuration string // Debug|x64
	Build         bool
}

// IsVC is whether the entry is a C++ project.
func (e *Entry) IsVC() bool {
	return strings.EqualFold(e.Type, VCType) || strings.EqualFold(filepath.Ext(e.Path), ".vcxproj")
}

var (
	projectLine = regexp.MustCompile(`^Project\("\{([^}]+)\}"\)\s*=\s*"([^"]*)",\s*"([^"]*)",\s*"\{([^}]+)\}"`)
	nestedLine  = regexp.MustCompile(`^\{([^}]+)\}\s*=\s*\{([^}]+)\}`)
	configLine  = regexp.MustCompile(`^\{([^}]+)\}\.([^.]+(?:\.[^.]+)*?)\.(ActiveCfg|Build\.0)\s*=\s*(.+)$`)
)

// ReadSolution reads a .sln file.
func ReadSolution(path string) (*Solution, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dir := filepath.Dir(path)
	s := &Solution{Path: path, Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))}
	byGUID := map[string]*Entry{}
	var current *Entry
	section := ""
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\ufeff"))
		switch {
		case projectLine.MatchString(line):
			m := projectLine.FindStringSubmatch(line)
			e := &Entry{Type: strings.ToUpper(m[1]), Name: m[2], GUID: strings.ToUpper(m[4]), Configs: map[string]ProjectConfig{}}
			if strings.EqualFold(m[1], folderType) {
				e.Folder = true
			} else {
				e.Path = filepath.Join(dir, native(m[3]))
			}
			byGUID[e.GUID] = e
			s.Entries = append(s.Entries, e)
			current = e
		case line == "EndProject":
			current = nil
		case strings.HasPrefix(line, "ProjectSection(SolutionItems)"):
			section = "items"
		case line == "EndProjectSection" || line == "EndGlobalSection":
			section = ""
		case strings.HasPrefix(line, "GlobalSection(NestedProjects)"):
			section = "nested"
		case strings.HasPrefix(line, "GlobalSection(SolutionConfigurationPlatforms)"):
			section = "configs"
		case strings.HasPrefix(line, "GlobalSection(ProjectConfigurationPlatforms)"):
			section = "projectConfigs"
		case section == "items" && current != nil:
			if k, _, ok := strings.Cut(line, "="); ok {
				current.Files = append(current.Files, filepath.Join(dir, native(strings.TrimSpace(k))))
			}
		case section == "nested":
			if m := nestedLine.FindStringSubmatch(line); m != nil {
				if e := byGUID[strings.ToUpper(m[1])]; e != nil {
					e.Parent = strings.ToUpper(m[2])
				}
			}
		case section == "configs":
			if k, _, ok := strings.Cut(line, "="); ok {
				s.Configurations = append(s.Configurations, strings.TrimSpace(k))
			}
		case section == "projectConfigs":
			m := configLine.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			e := byGUID[strings.ToUpper(m[1])]
			if e == nil {
				continue
			}
			c := e.Configs[m[2]]
			if m[3] == "ActiveCfg" {
				c.Configuration = strings.TrimSpace(m[4])
			} else {
				c.Build = true
			}
			e.Configs[m[2]] = c
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	for _, e := range s.Entries {
		if p := byGUID[e.Parent]; p != nil && p != e {
			p.Children = append(p.Children, e)
		}
	}
	return s, nil
}

// Within is the entry's solution folders and name, Engine\UE5.
func (s *Solution) Within(e *Entry) string {
	byGUID := map[string]*Entry{}
	for _, x := range s.Entries {
		byGUID[x.GUID] = x
	}
	path := e.Name
	seen := map[*Entry]bool{e: true}
	for p := byGUID[e.Parent]; p != nil && !seen[p]; p = byGUID[p.Parent] {
		seen[p] = true
		path = p.Name + `\` + path
	}
	return path
}

// Top are the entries not in a solution folder, folders first, by name.
func (s *Solution) Top() []*Entry {
	var out []*Entry
	ids := map[string]bool{}
	for _, e := range s.Entries {
		ids[e.GUID] = true
	}
	for _, e := range s.Entries {
		if e.Parent == "" || !ids[e.Parent] {
			out = append(out, e)
		}
	}
	return sorted(out)
}

func sorted(list []*Entry) []*Entry {
	out := append([]*Entry(nil), list...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Folder != out[j].Folder {
			return out[i].Folder
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// Projects are the C++ projects, in the file's order: Visual Studio's first
// project is the default startup project.
func (s *Solution) Projects() []*Entry {
	var out []*Entry
	for _, e := range s.Entries {
		if !e.Folder && e.IsVC() {
			out = append(out, e)
		}
	}
	return out
}

// ProjectConfig is what the project is built as in the solution
// configuration, Debug|x64. A solution without the mapping builds the
// project in the configuration of the same name.
func (s *Solution) ProjectConfig(e *Entry, solutionConfig string) ProjectConfig {
	if c, ok := e.Configs[solutionConfig]; ok && c.Configuration != "" {
		return c
	}
	return ProjectConfig{Configuration: solutionConfig, Build: len(e.Configs) == 0}
}

// Find lists the solutions at the top of dir that hold C++ projects, one
// named like the folder first.
func Find(dir string) []string {
	matches, _ := filepath.Glob(filepath.Join(dir, "*.sln"))
	var out []string
	for _, m := range matches {
		if HoldsVC(m) {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return named(out[i], dir) && !named(out[j], dir) })
	return out
}

func named(path, dir string) bool {
	return strings.EqualFold(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), filepath.Base(dir))
}

// HoldsVC is whether a solution file names a C++ project.
func HoldsVC(path string) bool {
	raw, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	text := strings.ToUpper(string(raw))
	return strings.Contains(text, VCType) || strings.Contains(text, ".VCXPROJ\"")
}
