package ue

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// The C/C++ extension builds, runs and debugs the project; what it cannot
// know of an Unreal one are project settings of it, by "c.<key>" in the
// .bmproj file. These write them.

// ErrNoCode is a project of Blueprints alone, with nothing to build.
var ErrNoCode = errors.New("there is no C++ code: add a class in the Unreal Editor first (Tools › New C++ Class)")

// ErrNoEngine is a project whose engine was not found.
var ErrNoEngine = errors.New("its engine was not found: set the engine's folder in Settings")

// Generated is the file the settings need, which Generate writes.
func (p *Project) Generated() string { return p.generated(runtime.GOOS) }

func (p *Project) generated(goos string) string {
	if goos == "windows" && p.Plugin == "" {
		return filepath.Join(p.Dir, p.Name+".sln")
	}
	return filepath.Join(p.Dir, "compile_commands.json")
}

// Ready says why the C/C++ extension cannot have the project, or nil.
func (p *Project) Ready() error {
	if p.Target("Editor") == "" {
		return ErrNoCode
	}
	if p.Engine == "" {
		return ErrNoEngine
	}
	return nil
}

// CSettings are the C/C++ extension's settings for the project: build the
// editor with the game's modules, and debug it with the project open.
func (p *Project) CSettings() map[string]string { return p.cSettings(runtime.GOOS) }

func (p *Project) cSettings(goos string) map[string]string {
	if p.Plugin != "" {
		return p.pluginSettings(goos)
	}
	if goos == "windows" {
		// Without them it takes Debug: a game's .exe nobody built.
		return map[string]string{
			"c.solution": p.Name + ".sln", "c.configuration": "Development Editor", "c.platform": "Win64",
			"c.startupProject": p.Name, // the engine's own project is there too
		}
	}
	return map[string]string{
		"c.system":       "compdb", // over the Makefile and CMakeLists.txt Unreal writes too
		"c.program":      p.editorProgram(goos),
		"c.programArgs":  quote(p.File),
		"c.buildCommand": p.unixBuild(goos),
	}
}

func (p *Project) unixBuild(goos string) string {
	build := p.batch(goos, "", platform(goos)+"/Build.sh")
	return strings.Join([]string{quote(build), p.Target("Editor"), platform(goos), "Development", quote("-Project=" + p.File), "-WaitMutex"}, " ")
}

func quote(s string) string {
	if strings.ContainsAny(s, " \t'") {
		return `"` + s + `"`
	}
	return s
}

// file is a .bmproj, as the editor writes it.
type file struct {
	Name     string            `json:"name"`
	Kind     string            `json:"kind"`
	Settings map[string]string `json:"settings,omitempty"`
	Run      json.RawMessage   `json:"run,omitempty"`
	Debug    json.RawMessage   `json:"debug,omitempty"`
}

func readFile(dir string) (string, file, error) {
	found := withExt(dir, ".bmproj")
	if len(found) != 1 {
		return "", file{}, fmt.Errorf("%d .bmproj files in %s, where one holds the project's settings", len(found), dir)
	}
	raw, err := os.ReadFile(found[0])
	if err != nil {
		return "", file{}, fmt.Errorf("read the project file: %w", err)
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return "", file{}, fmt.Errorf("%s: %w", filepath.Base(found[0]), err)
	}
	return found[0], f, nil
}

// Untouched says whether the project has none of the settings Setup
// writes: one the user set up stays as it is.
func (p *Project) Untouched() bool {
	_, f, err := readFile(p.Dir)
	if err != nil {
		return false
	}
	for k := range p.CSettings() {
		if f.Settings[k] != "" {
			return false
		}
	}
	return true
}

// Setup writes the settings into the .bmproj file, over those there, and
// answers the ones it changed as key=value. The rest of the file stays.
func (p *Project) Setup() ([]string, error) {
	if err := p.Ready(); err != nil {
		return nil, err
	}
	if !exists(p.Generated()) {
		return nil, fmt.Errorf("%s is missing: generate the project files first", filepath.Base(p.Generated()))
	}
	path, f, err := readFile(p.Dir)
	if err != nil {
		return nil, err
	}
	changed := []string{}
	if f.Settings == nil {
		f.Settings = map[string]string{}
	}
	for k, v := range p.CSettings() {
		if f.Settings[k] != v {
			f.Settings[k] = v
			changed = append(changed, k+"="+v)
		}
	}
	if len(changed) == 0 {
		return changed, nil
	}
	// The kind picks the extension whose toolbar shows: a folder opened
	// before it had a solution is of none.
	if f.Kind == "" || f.Kind == "empty" {
		f.Kind = "cpp"
	}
	slices.Sort(changed)
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return nil, err
	}
	return changed, write(path, append(bytes.TrimSpace(raw), '\n'))
}

func write(path string, raw []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	return err
}
