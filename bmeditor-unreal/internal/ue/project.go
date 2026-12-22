// Package ue knows an Unreal project on disk: its .uproject, its engine,
// its modules and targets, and the command lines of the engine's tools.
package ue

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Project is the .uproject at the top of the open folder, or the host of
// the .uplugin there (plugin.go).
type Project struct {
	Name        string   `json:"name"`
	File        string   `json:"file"` // the .uproject
	Dir         string   `json:"dir"`
	Plugin      string   `json:"plugin"`      // the .uplugin, "" for a project
	Association string   `json:"association"` // EngineAssociation: 5.8, a {GUID}, or "" for an engine above the project
	Engine      string   `json:"engine"`      // the folder that holds Engine/, "" when not found
	Version     string   `json:"version"`     // the engine's, 5.8.4
	Installed   bool     `json:"installed"`   // the launcher's engine, not one built from source
	Targets     []Target `json:"targets"`     // none in a Blueprint-only project
	Modules     []Module `json:"modules"`
}

// Target is a Source/<Name>.Target.cs.
type Target struct {
	Name string `json:"name"`
	Type string `json:"type"` // Game, Editor, Client, Server or Program
}

// Module is a folder with a <Name>.Build.cs.
type Module struct {
	Name string `json:"name"`
	Dir  string `json:"dir"`
}

// Find is the .uproject in root, "" when there is none.
func Find(root string) string {
	files := withExt(root, ".uproject")
	if len(files) == 0 {
		return ""
	}
	return files[0]
}

// File is the .uproject of what is in root: its own, or a plugin's host.
func File(root string) string {
	if file := Find(root); file != "" {
		return file
	}
	if len(withExt(root, ".uplugin")) > 0 {
		return hostFile(root)
	}
	return ""
}

// Open reads the project or the plugin in root; nil without either. engine is
// the user's own engine folder, "" to find the one the project names.
func Open(root, engine string) (*Project, error) {
	file := Find(root)
	if file == "" {
		if plugins := withExt(root, ".uplugin"); len(plugins) > 0 {
			return openPlugin(plugins[0], engine)
		}
		return nil, nil
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("read the project: %w", err)
	}
	var d struct{ EngineAssociation string }
	if err := json.Unmarshal(trimBOM(raw), &d); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	p := &Project{
		Name: strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), File: file, Dir: root,
		Association: d.EngineAssociation, Targets: targets(root), Modules: modules(root),
	}
	if engine != "" {
		p.Engine = engineRoot(engine)
	} else {
		p.Engine = findEngine(d.EngineAssociation, root)
	}
	p.readEngine()
	return p, nil
}

func (p *Project) readEngine() {
	if p.Engine != "" {
		p.Version = version(p.Engine)
		p.Installed = exists(filepath.Join(p.Engine, "Engine", "Build", "InstalledBuild.txt"))
	}
}

// Target is the first target of a type, "" when there is none.
func (p *Project) Target(kind string) string {
	for _, t := range p.Targets {
		if t.Type == kind {
			return t.Name
		}
	}
	return ""
}

var (
	targetFile = regexp.MustCompile(`(?i)^(.+)\.target\.cs$`)
	buildFile  = regexp.MustCompile(`(?i)^(.+)\.build\.cs$`)
	targetType = regexp.MustCompile(`\bType\s*=\s*TargetType\.(\w+)`)
)

func targets(root string) []Target {
	out := []Target{}
	dir := filepath.Join(root, "Source")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		m := targetFile.FindStringSubmatch(e.Name())
		if m == nil || e.IsDir() {
			continue
		}
		t := Target{Name: m[1], Type: "Game"}
		raw, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		if found := targetType.FindSubmatch(raw); found != nil {
			t.Type = string(found[1])
		} else if strings.HasSuffix(t.Name, "Editor") {
			t.Type = "Editor"
		}
		out = append(out, t)
	}
	return out
}

// modules are the game's and its plugins', the game's first.
func modules(root string) []Module {
	out := []Module{}
	for _, top := range []string{"Source", "Plugins"} {
		_ = filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				switch d.Name() {
				case "Intermediate", "Binaries", "Content", "Saved", "ThirdParty", ".git":
					return filepath.SkipDir
				}
				return nil
			}
			if m := buildFile.FindStringSubmatch(d.Name()); m != nil {
				out = append(out, Module{Name: m[1], Dir: filepath.Dir(path)})
			}
			return nil
		})
	}
	return out
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func trimBOM(raw []byte) []byte { return []byte(strings.TrimPrefix(string(raw), "\ufeff")) }

// withExt are the files of an extension in dir, by name. Not a glob: a
// folder's [ ] mean something in one, and Windows' have no escape.
func withExt(dir, ext string) []string {
	var out []string
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), ext) {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}
