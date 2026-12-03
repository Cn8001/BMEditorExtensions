package bmext

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"
)

// The extensions of this repository are installed side by side: one must
// not take what another serves. The editor loads them in the order of
// their names; where two claim a file extension the later wins, and the
// first project kind whose rules match a folder is its kind.

// sharedExtensions are file extensions two extensions may both claim, and
// why that is right.
var sharedExtensions = map[string]string{}

type installed struct {
	dir string
	m   Manifest
}

// repository is every extension in this repository's git checkout, in the
// editor's order.
func repository(t *testing.T) []installed {
	t.Helper()
	out, err := exec.Command("git", "-C", "..", "ls-files", "*/bmext.json").Output()
	if err != nil {
		t.Skip("not in the extensions repository's git checkout")
	}
	var list []installed
	for _, f := range strings.Fields(string(out)) {
		if strings.Count(f, "/") != 1 || strings.HasPrefix(f, "bmext/") {
			continue
		}
		dir := filepath.Join("..", filepath.Dir(filepath.FromSlash(f)))
		m, err := Read(dir)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		list = append(list, installed{dir, m})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].m.Name < list[j].m.Name })
	return list
}

func TestConflicts_FileExtensionsHaveOneOwner(t *testing.T) {
	owner := map[string]string{}
	for _, e := range repository(t) {
		for _, l := range e.m.Languages {
			for _, x := range l.Extensions {
				x = strings.ToLower(x)
				if prev, ok := owner[x]; ok && prev != e.m.Name && sharedExtensions[x] == "" {
					t.Errorf("%s is claimed by %s and %s: %s would win; say why in sharedExtensions if that is right", x, prev, e.m.Name, e.m.Name)
				}
				owner[x] = e.m.Name
			}
		}
	}
}

func TestConflicts_LanguageIDsAndDebuggers(t *testing.T) {
	language := map[string]string{}
	debugger := map[string]string{}
	for _, e := range repository(t) {
		for _, l := range e.m.Languages {
			if prev, ok := language[l.ID]; ok {
				t.Errorf("language %s is declared by %s and %s", l.ID, prev, e.m.Name)
			}
			language[l.ID] = e.m.Name
		}
		// One extension may offer several debuggers for a language (gdb
		// and lldb); two extensions may not.
		for _, d := range e.m.Debuggers {
			for _, l := range d.Languages {
				if prev, ok := debugger[l]; ok && prev != e.m.Name {
					t.Errorf("%s debugs %s, which %s debugs already", e.m.Name, l, prev)
				}
				debugger[l] = e.m.Name
			}
		}
	}
}

// guess is the editor's guess of a folder's kind (internal/project's
// guessKind with every extension's kinds): Go, then every kind's content
// rules, then every kind's globs.
func guess(list []installed, folder string) string {
	if _, err := os.Stat(filepath.Join(folder, "go.mod")); err == nil {
		return "go"
	}
	for _, e := range list {
		for _, k := range e.m.ProjectKinds {
			if sure(folder, k.DetectIf) {
				return k.Kind
			}
		}
	}
	for _, e := range list {
		for _, k := range e.m.ProjectKinds {
			for _, g := range k.Detect {
				if m, _ := filepath.Glob(filepath.Join(folder, g)); len(m) > 0 {
					return k.Kind
				}
			}
		}
	}
	return "empty"
}

// sure is the editor's detectIf.
func sure(folder string, rules []DetectRule) bool {
	for _, r := range rules {
		matches, _ := filepath.Glob(filepath.Join(folder, r.Glob))
		for _, m := range matches {
			f, err := os.Open(m)
			if err != nil {
				continue
			}
			head, _ := io.ReadAll(io.LimitReader(f, 1<<20))
			f.Close()
			if strings.Contains(strings.ToUpper(string(head)), strings.ToUpper(r.Contains)) {
				return true
			}
		}
	}
	return false
}

func TestConflicts_ProjectKindsTellTheirFoldersApart(t *testing.T) {
	list := repository(t)
	kinds := map[string]string{}
	for _, e := range list {
		for _, k := range e.m.ProjectKinds {
			if prev, ok := kinds[k.Kind]; ok {
				t.Errorf("project kind %s is declared by %s and %s", k.Kind, prev, e.m.Name)
			}
			kinds[k.Kind] = e.m.Name
		}
	}
	// Fixtures of the extensions, and the kind each must be.
	cases := []struct{ folder, want string }{
		{"bmeditor-c/testdata/vs-solution", "cpp"},   // a .sln of C++: not C#'s, which sorts later
		{"bmeditor-c/testdata/cmake-project", "cpp"}, // CMakePresets.json
		{"bmeditor-c/testdata/make-project", "c"},    // a Makefile with CFLAGS, sources in src/
		{"bmeditor-csharp/internal/dotnet/testdata/unity", "csharp"},
	}
	for _, c := range cases {
		folder := filepath.Join("..", filepath.FromSlash(c.folder))
		if _, err := os.Stat(folder); err != nil {
			t.Errorf("%s: %v", c.folder, err)
			continue
		}
		if got := guess(list, folder); got != c.want {
			t.Errorf("%s opens as %s, want %s", c.folder, got, c.want)
		}
	}
	// A new project of each kind opens as that kind again.
	for _, e := range list {
		for _, k := range e.m.ProjectKinds {
			if k.Template == "" {
				continue
			}
			folder := filepath.Join(e.dir, filepath.FromSlash(k.Template))
			if got := guess(list, folder); got != k.Kind && !slices.Contains(templateExceptions, k.Kind) {
				t.Errorf("a new %s project (%s) opens as %s", k.Kind, k.Template, got)
			}
		}
	}
}

// templateExceptions are kinds whose template is not enough to tell them:
// a Unity package is a folder of C# like any other until Unity opens it.
var templateExceptions = []string{"upm"}

// C and C++ folders are told apart: a sign of C++ makes the folder C++,
// and one of C alone keeps it C.
func TestConflicts_CAndCppFoldersAreToldApart(t *testing.T) {
	list := repository(t)
	cases := []struct {
		files map[string]string
		want  string
	}{
		{map[string]string{"main.c": ""}, "c"},
		{map[string]string{"main.c": "", "util.cpp": ""}, "cpp"},
		{map[string]string{"Makefile": "CFLAGS = -O2\n", "src/main.c": ""}, "c"},
		{map[string]string{"Makefile": "CFLAGS = -O2\nCXXFLAGS = -O2\n", "src/main.cpp": ""}, "cpp"},
		{map[string]string{"Makefile": "CXXFLAGS = -std=c++20\n"}, "cpp"},
		{map[string]string{"main.cc": "", "list.h": ""}, "cpp"},
	}
	for _, c := range cases {
		dir := t.TempDir()
		var names []string
		for name, text := range c.files {
			names = append(names, name)
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		sort.Strings(names)
		if got := guess(list, dir); got != c.want {
			t.Errorf("%v opens as %s, want %s", names, got, c.want)
		}
	}
}
