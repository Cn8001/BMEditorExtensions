package ue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// A plugin in a folder of its own has no solution, and Unreal Build Tool
// compiles nothing without a project. So it gets a host: a small project
// in its Intermediate folder, which no repository keeps, with a target of
// the plugin's modules. Its sources stay where they are: the host names
// the plugin's folder as a root of its own. (AdditionalPluginDirectories
// finds plugins only below the folders it names, so it would need the
// plugin's parent, and read every folder beside it.)
//
// There are two: Unreal Build Tool writes a file's flags to the same .rsp
// for a build and for the database, and a build with Visual C++ would leave
// clangd flags it misreads.
const (
	hostName  = "Host"  // built and run
	indexName = "Index" // for compile_commands.json alone
)

// module is one of a .uplugin's, which a .uproject lists the same way.
type module struct {
	Name          string
	Type          string
	LoadingPhase  string   `json:",omitempty"`
	PlatformAllow []string `json:"PlatformAllowList,omitempty"`
	PlatformDeny  []string `json:"PlatformDenyList,omitempty"`
}

type plugin struct {
	EngineVersion string
	Modules       []module
	Plugins       []json.RawMessage // the ones it needs
}

func readPlugin(file string) (plugin, error) {
	var d plugin
	raw, err := os.ReadFile(file)
	if err != nil {
		return d, fmt.Errorf("read the plugin: %w", err)
	}
	if err := json.Unmarshal(trimBOM(raw), &d); err != nil {
		return d, fmt.Errorf("%s: %w", filepath.Base(file), err)
	}
	return d, nil
}

// openPlugin is the plugin whose .uplugin is file, as a project: its host's.
func openPlugin(file, engine string) (*Project, error) {
	d, err := readPlugin(file)
	if err != nil {
		return nil, err
	}
	dir := filepath.Dir(file)
	p := &Project{
		Name: strings.TrimSuffix(filepath.Base(file), filepath.Ext(file)), File: hostFile(dir), Dir: dir, Plugin: file,
		Targets: []Target{}, Modules: modules(dir),
	}
	if len(d.Modules) > 0 {
		p.Targets = []Target{{Name: hostName + "Editor", Type: "Editor"}}
	}
	p.Association = majorMinor(d.EngineVersion)
	if engine != "" {
		p.Engine = engineRoot(engine)
	} else {
		p.Engine = pluginEngine(dir, p.Association)
	}
	p.readEngine()
	return p, nil
}

func hostFile(dir string) string { return hostNamed(dir, hostName) }

func hostNamed(dir, name string) string {
	return filepath.Join(dir, "Intermediate", name, name+".uproject")
}

func majorMinor(v string) string {
	if parts := strings.Split(v, "."); len(parts) >= 2 {
		return parts[0] + "." + parts[1]
	}
	return v
}

// pluginEngine is the engine of the project or engine the plugin is in,
// else the one its EngineVersion names, else the newest there is: a
// plugin's version is often ahead of, or behind, what is installed.
func pluginEngine(dir, association string) string {
	for up := filepath.Dir(dir); ; up = filepath.Dir(up) {
		if file := Find(up); file != "" {
			if p, err := Open(up, ""); err == nil && p != nil && p.Engine != "" {
				return p.Engine
			}
		}
		if isEngine(up) {
			return up
		}
		if filepath.Dir(up) == up {
			break
		}
	}
	if association != "" {
		if e := findEngine(association, dir); e != "" {
			return e
		}
	}
	return newest(allEngines())
}

func newest(dirs []string) string {
	best, bestVersion := "", [3]int{}
	for _, d := range dirs {
		if !isEngine(d) {
			continue
		}
		var v [3]int
		_, _ = fmt.Sscanf(version(d), "%d.%d.%d", &v[0], &v[1], &v[2])
		if best == "" || v[0] > bestVersion[0] || v[0] == bestVersion[0] && (v[1] > bestVersion[1] || v[1] == bestVersion[1] && v[2] > bestVersion[2]) {
			best, bestVersion = filepath.Clean(d), v
		}
	}
	return best
}

// Prepare writes the plugin's hosts, which Generate and the build read.
func (p *Project) Prepare() error {
	if p.Plugin == "" {
		return nil
	}
	if err := p.writeHost(runtime.GOOS, hostName); err != nil {
		return err
	}
	return p.writeHost(runtime.GOOS, indexName)
}

func (p *Project) writeHost(goos, name string) error {
	d, err := readPlugin(p.Plugin)
	if err != nil {
		return err
	}
	file := hostNamed(p.Dir, name)
	dir := filepath.Dir(file)
	if d.Plugins == nil {
		d.Plugins = []json.RawMessage{}
	}
	project, err := json.MarshalIndent(map[string]any{
		"FileVersion": 3, "Description": "Made by BMEditor to compile " + p.Name + " on its own.",
		"AdditionalRootDirectories": []string{"../.."}, "Modules": d.Modules, "Plugins": d.Plugins,
	}, "", "\t")
	if err != nil {
		return err
	}
	var names []string
	for _, m := range d.Modules {
		// The editor's target takes no module of another program.
		if m.Type != "Program" && m.Type != "ServerOnly" && m.Type != "ClientOnly" {
			names = append(names, `"`+m.Name+`"`)
		}
	}
	files := map[string]string{
		file: string(project) + "\n",
		filepath.Join(dir, "Source", name+"Editor.Target.cs"): `using UnrealBuildTool;

public class ` + name + `EditorTarget : TargetRules
{
	public ` + name + `EditorTarget(TargetInfo Target) : base(Target)
	{
		Type = TargetType.Editor;
		DefaultBuildSettings = BuildSettingsVersion.Latest;
		IncludeOrderVersion = EngineIncludeOrderVersion.Latest;
		ExtraModuleNames.AddRange(new string[] { ` + strings.Join(names, ", ") + ` });
	}
}
`,
	}
	if goos == "windows" && name == hostName {
		// A script of its own: cmd.exe reads a command line wrong when both
		// the program's path and an argument have spaces.
		files[filepath.Join(dir, "Build.bat")] = "@echo off\r\ncall \"" + p.batch(goos, "Build.bat", "") + "\" " + hostName +
			"Editor Win64 Development \"-Project=%~dp0" + hostName + ".uproject\" -WaitMutex\r\n"
	}
	if err := os.MkdirAll(filepath.Join(dir, "Source"), 0o755); err != nil {
		return err
	}
	for path, text := range files {
		// Unreal Build Tool starts over when a target's file is newer.
		if old, err := os.ReadFile(path); err == nil && string(old) == text {
			continue
		}
		if err := write(path, []byte(text)); err != nil {
			return err
		}
	}
	return nil
}

func (p *Project) generatePlugin(goos string) Command {
	sep := "/"
	if goos == "windows" {
		sep = `\`
	}
	return Command{Program: p.batch(goos, "Build.bat", "RunUBT.sh"), Args: []string{
		"-mode=GenerateClangDatabase", "-project=" + hostNamed(p.Dir, indexName), "-Include=" + p.Dir + sep + "Source" + sep + "...",
		"-OutputDir=" + p.Dir, indexName + "Editor", platform(goos), "Development",
	}, Dir: p.Dir}
}

// pluginSettings are the C/C++ extension's for a plugin: a database on
// every system, as a solution lists the host's files and not the plugin's.
func (p *Project) pluginSettings(goos string) map[string]string {
	out := map[string]string{
		"c.system":      "compdb",
		"c.program":     p.editorProgram(goos),
		"c.programArgs": quote(filepath.ToSlash(p.File)),
	}
	if goos == "windows" {
		out["c.buildCommand"] = "Intermediate/" + hostName + "/Build.bat"
	} else {
		out["c.buildCommand"] = p.unixBuild(goos)
	}
	return out
}
