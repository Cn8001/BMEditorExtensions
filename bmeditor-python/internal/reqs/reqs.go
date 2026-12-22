// Package reqs reads requirements files, and writes them from what is
// installed or from what the project imports.
package reqs

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/pkgs"
)

//go:embed imports.py
var importsScript string

// Files are the project's requirements files, relative to root.
func Files(root string) []string {
	out := []string{}
	for _, g := range []string{"requirements*.txt", filepath.Join("requirements", "*.txt"), "*-requirements.txt"} {
		m, _ := filepath.Glob(filepath.Join(root, g))
		for _, p := range m {
			if rel, err := filepath.Rel(root, p); err == nil && !slices.Contains(out, rel) {
				out = append(out, rel)
			}
		}
	}
	return out
}

type Requirement struct {
	Name   string // as indexes compare it
	Exact  string // the version of name==version
	Marker bool   // only on some systems or Pythons
}

var (
	line  = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]*)\s*(\[[^\]]*\])?\s*(.*)$`)
	exact = regexp.MustCompile(`^={2,3}\s*([^\s,;*]+)$`)
	// include is -r other.txt, in its spellings.
	include = regexp.MustCompile(`^(?:-r|--requirement)[\s=]*(.+)$`)
)

// Read reads a requirements file and those it includes. What names no
// package (a URL, a path, an option) is left out.
func Read(path string) ([]Requirement, error) { return read(path, map[string]bool{}) }

func read(path string, seen map[string]bool) ([]Requirement, error) {
	path = filepath.Clean(path)
	if seen[path] {
		return nil, nil
	}
	seen[path] = true
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parse(string(b), path, seen)
}

// Project are the dependencies pyproject.toml names, without its extras
// and groups: those may be left out on purpose.
func Project(root string) []Requirement {
	var p struct {
		Project struct {
			Dependencies []string `toml:"dependencies"`
		} `toml:"project"`
	}
	path := filepath.Join(root, "pyproject.toml")
	if _, err := toml.DecodeFile(path, &p); err != nil {
		return nil
	}
	out, _ := parse(strings.Join(p.Project.Dependencies, "\n"), path, map[string]bool{})
	return out
}

func parse(b, path string, seen map[string]bool) ([]Requirement, error) {
	text := strings.ReplaceAll(strings.ReplaceAll(strings.TrimPrefix(b, "\ufeff"), "\r\n", "\n"), "\\\n", " ")
	var out []Requirement
	for l := range strings.Lines(text) {
		l = strings.TrimSpace(l)
		if i := strings.Index(l, " #"); i >= 0 {
			l = strings.TrimSpace(l[:i])
		}
		if m := include.FindStringSubmatch(l); m != nil {
			more, err := read(filepath.Join(filepath.Dir(path), strings.TrimSpace(m[1])), seen)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
			continue
		}
		if i := strings.Index(l, " --"); i >= 0 { // --hash
			l = strings.TrimSpace(l[:i])
		}
		m := line.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		spec, _, marker := strings.Cut(m[3], ";")
		spec = strings.Trim(strings.TrimSpace(spec), "()")
		if spec != "" && !strings.ContainsAny(spec[:1], "=<>!~@") {
			continue // ./a/path or a file
		}
		r := Requirement{Name: pkgs.Normal(m[1]), Marker: marker}
		if e := exact.FindStringSubmatch(spec); e != nil {
			r.Exact = e[1]
		}
		out = append(out, r)
	}
	return out, nil
}

// Missing are the requirements the environment does not meet, as far as
// names and == versions say; one with a marker may not be meant for it.
func Missing(want []Requirement, have []pkgs.Package) []string {
	versions := map[string]string{}
	for _, p := range have {
		versions[pkgs.Normal(p.Name)] = p.Version
	}
	out := []string{}
	for _, r := range want {
		v, ok := versions[r.Name]
		local, _, _ := strings.Cut(v, "+")
		switch {
		case r.Marker:
		case !ok:
			out = append(out, r.Name)
		case r.Exact != "" && r.Exact != v && r.Exact != local && !sameVersion(r.Exact, local):
			out = append(out, r.Name+"=="+r.Exact)
		}
	}
	return out
}

// sameVersion takes 1.0 and 1.0.0 as one.
func sameVersion(a, b string) bool {
	trim := func(s string) string {
		for strings.HasSuffix(s, ".0") {
			s = strings.TrimSuffix(s, ".0")
		}
		return s
	}
	return trim(a) == trim(b)
}

// Freeze is a requirements file of what is installed: all of it, or only
// what nothing else needs.
func Freeze(have []pkgs.Package, all bool) string {
	var b strings.Builder
	for _, p := range have {
		switch pkgs.Normal(p.Name) {
		case "pip", "setuptools", "wheel":
			continue
		}
		if !all && !p.Top || p.Editable {
			continue
		}
		b.WriteString(pin(p) + "\n")
	}
	return b.String()
}

func pin(p pkgs.Package) string {
	if p.URL != "" {
		return p.Name + " @ " + p.URL
	}
	return p.Name + "==" + p.Version
}

// Scan is a requirements file of what the project imports. Unknown are the
// imports no package is known for, with where they are.
type Scan struct {
	Text    string   `json:"text"`
	Unknown []string `json:"unknown"`
	Broken  []string `json:"broken"` // files that do not parse
}

func FromImports(ctx context.Context, i interp.Interpreter, root string) (Scan, error) {
	b, err := pkgs.Script(ctx, i.Path, importsScript, root, root)
	if err != nil {
		return Scan{}, fmt.Errorf("read the imports: %w", err)
	}
	var found struct {
		Imports []struct {
			Name    string        `json:"name"`
			At      string        `json:"at"`
			Package *pkgs.Package `json:"package"`
		} `json:"imports"`
		Broken []string `json:"broken"`
	}
	if err := json.Unmarshal(b, &found); err != nil {
		return Scan{}, err
	}
	out := Scan{Unknown: []string{}, Broken: found.Broken}
	lines := map[string]string{}
	for _, im := range found.Imports {
		if im.Package != nil {
			lines[pkgs.Normal(im.Package.Name)] = im.Package.Name + "==" + im.Package.Version
		} else if name, ok := known[im.Name]; ok {
			if _, there := lines[pkgs.Normal(name)]; !there {
				lines[pkgs.Normal(name)] = name
			}
		} else {
			out.Unknown = append(out.Unknown, im.Name+" ("+im.At+")")
		}
	}
	keys := make([]string, 0, len(lines))
	for k := range lines {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		out.Text += lines[k] + "\n"
	}
	return out, nil
}
