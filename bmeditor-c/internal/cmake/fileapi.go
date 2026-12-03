package cmake

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const client = "client-bmeditor"

func hostSystemName() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "Darwin"
	}
	return "Linux"
}

// WriteQuery asks CMake, through its File API, for the code model and the
// toolchains at the next configure of the build folder.
func WriteQuery(build string) error {
	dir := filepath.Join(build, ".cmake", "api", "v1", "query", client)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	query := `{"requests":[{"kind":"codemodel","version":2},{"kind":"toolchains","version":1}]}` + "\n"
	return os.WriteFile(filepath.Join(dir, "query.json"), []byte(query), 0o644)
}

// Model is what a configure's reply says, for one configuration.
type Model struct {
	Project   string
	Source    string
	Build     string
	Targets   []Target
	Compilers map[string]Compiler // by language: C, CXX
}

// Compiler is a toolchain's compiler.
type Compiler struct {
	Path string
	ID   string // GNU, Clang, MSVC...
	// Variant is Clang's front end: MSVC for clang-cl.
	Variant string
}

// Target is a CMake target.
type Target struct {
	Name      string
	Type      string // EXECUTABLE, STATIC_LIBRARY, SHARED_LIBRARY, UTILITY...
	Artifacts []string
	Sources   []Source
	Groups    []Group
	Dir       string // the target's folder in the build tree
}

// Source is a target's source file.
type Source struct {
	Path      string // absolute
	Group     int    // its compile group, -1 for none (a header)
	Generated bool
}

// Group is a compile group: what compiles a target's sources of one
// language.
type Group struct {
	Language  string
	Fragments []string
	Includes  []Include
	Defines   []string
	Standard  string
	Sysroot   string
}

// Include is an include folder.
type Include struct {
	Path   string
	System bool
}

// ErrNoReply is a build folder CMake has not configured with the query.
var ErrNoReply = errors.New("CMake has not configured this build folder yet")

// ReadReply reads the newest reply in the build folder, for configuration
// (a build type; the first when empty or not there).
func ReadReply(build, configuration string) (*Model, error) {
	replyDir := filepath.Join(build, ".cmake", "api", "v1", "reply")
	indexes, _ := filepath.Glob(filepath.Join(replyDir, "index-*.json"))
	if len(indexes) == 0 {
		return nil, ErrNoReply
	}
	sort.Strings(indexes)
	var index struct {
		Reply map[string]json.RawMessage `json:"reply"`
	}
	if err := readJSON(indexes[len(indexes)-1], &index); err != nil {
		return nil, err
	}
	var mine struct {
		Query struct {
			Responses []struct {
				Kind     string `json:"kind"`
				JSONFile string `json:"jsonFile"`
			} `json:"responses"`
		} `json:"query.json"`
	}
	if err := json.Unmarshal(index.Reply[client], &mine); err != nil || len(mine.Query.Responses) == 0 {
		return nil, ErrNoReply
	}
	m := &Model{Build: build, Compilers: map[string]Compiler{}}
	for _, r := range mine.Query.Responses {
		switch r.Kind {
		case "codemodel":
			if err := readCodemodel(replyDir, r.JSONFile, configuration, m); err != nil {
				return nil, err
			}
		case "toolchains":
			readToolchains(replyDir, r.JSONFile, m)
		}
	}
	return m, nil
}

func readCodemodel(replyDir, file, configuration string, m *Model) error {
	var cm struct {
		Paths struct {
			Source string `json:"source"`
			Build  string `json:"build"`
		} `json:"paths"`
		Configurations []struct {
			Name     string `json:"name"`
			Projects []struct {
				Name string `json:"name"`
			} `json:"projects"`
			Targets []struct {
				Name     string `json:"name"`
				JSONFile string `json:"jsonFile"`
			} `json:"targets"`
		} `json:"configurations"`
	}
	if err := readJSON(filepath.Join(replyDir, file), &cm); err != nil {
		return err
	}
	if len(cm.Configurations) == 0 {
		return ErrNoReply
	}
	m.Source, m.Build = filepath.FromSlash(cm.Paths.Source), filepath.FromSlash(cm.Paths.Build)
	c := cm.Configurations[0]
	for _, x := range cm.Configurations {
		if strings.EqualFold(x.Name, configuration) {
			c = x
		}
	}
	if len(c.Projects) > 0 {
		m.Project = c.Projects[0].Name
	}
	for _, t := range c.Targets {
		target, err := readTarget(replyDir, t.JSONFile, m)
		if err != nil {
			continue
		}
		m.Targets = append(m.Targets, target)
	}
	return nil
}

func readTarget(replyDir, file string, m *Model) (Target, error) {
	var raw struct {
		Name      string `json:"name"`
		Type      string `json:"type"`
		Artifacts []struct {
			Path string `json:"path"`
		} `json:"artifacts"`
		Paths struct {
			Build string `json:"build"`
		} `json:"paths"`
		Sources []struct {
			Path              string `json:"path"`
			CompileGroupIndex *int   `json:"compileGroupIndex"`
			IsGenerated       bool   `json:"isGenerated"`
		} `json:"sources"`
		CompileGroups []struct {
			Language  string `json:"language"`
			Fragments []struct {
				Fragment string `json:"fragment"`
			} `json:"compileCommandFragments"`
			Includes []struct {
				Path     string `json:"path"`
				IsSystem bool   `json:"isSystem"`
			} `json:"includes"`
			Defines []struct {
				Define string `json:"define"`
			} `json:"defines"`
			LanguageStandard struct {
				Standard string `json:"standard"`
			} `json:"languageStandard"`
			Sysroot struct {
				Path string `json:"path"`
			} `json:"sysroot"`
		} `json:"compileGroups"`
	}
	if err := readJSON(filepath.Join(replyDir, file), &raw); err != nil {
		return Target{}, err
	}
	t := Target{Name: raw.Name, Type: raw.Type, Dir: filepath.Join(m.Build, filepath.FromSlash(raw.Paths.Build))}
	for _, a := range raw.Artifacts {
		t.Artifacts = append(t.Artifacts, abs(m.Build, a.Path))
	}
	for _, s := range raw.Sources {
		src := Source{Path: abs(m.Source, s.Path), Group: -1, Generated: s.IsGenerated}
		if s.CompileGroupIndex != nil {
			src.Group = *s.CompileGroupIndex
		}
		t.Sources = append(t.Sources, src)
	}
	for _, g := range raw.CompileGroups {
		group := Group{Language: g.Language, Standard: g.LanguageStandard.Standard, Sysroot: g.Sysroot.Path}
		for _, f := range g.Fragments {
			group.Fragments = append(group.Fragments, f.Fragment)
		}
		for _, inc := range g.Includes {
			group.Includes = append(group.Includes, Include{Path: abs(m.Source, inc.Path), System: inc.IsSystem})
		}
		for _, d := range g.Defines {
			group.Defines = append(group.Defines, d.Define)
		}
		t.Groups = append(t.Groups, group)
	}
	return t, nil
}

func readToolchains(replyDir, file string, m *Model) {
	var tc struct {
		Toolchains []struct {
			Language string `json:"language"`
			Compiler struct {
				Path                       string `json:"path"`
				ID                         string `json:"id"`
				CommandLineFrontendVariant string `json:"commandLineFrontendVariant"`
			} `json:"compiler"`
		} `json:"toolchains"`
	}
	if readJSON(filepath.Join(replyDir, file), &tc) != nil {
		return
	}
	for _, t := range tc.Toolchains {
		m.Compilers[t.Language] = Compiler{Path: filepath.FromSlash(t.Compiler.Path), ID: t.Compiler.ID, Variant: t.Compiler.CommandLineFrontendVariant}
	}
}

func readJSON(path string, v any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func abs(dir, path string) string {
	path = filepath.FromSlash(path)
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(dir, path)
}
