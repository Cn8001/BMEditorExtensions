package ue

import (
	"path/filepath"
	"runtime"
	"strings"
)

// Command is a command line of one of the engine's tools.
type Command struct {
	Program string
	Args    []string
	Dir     string
}

func (p *Project) batch(goos string, windows, unix string) string {
	name := unix
	if goos == "windows" {
		name = windows
	}
	return filepath.Join(p.Engine, "Engine", "Build", "BatchFiles", filepath.FromSlash(name))
}

// PackageOptions are the Package form's.
type PackageOptions struct {
	Platform      string `json:"platform"`
	Configuration string `json:"configuration"` // DebugGame, Development, Shipping...
	Target        string `json:"target"`        // "" when the project has one game target
	Output        string `json:"output"`        // relative to the project, or absolute
	Maps          string `json:"maps"`          // separated by commas, spaces or +; "" for the project's
	Clean         bool   `json:"clean"`
	Pak           bool   `json:"pak"`
	Distribution  bool   `json:"distribution"`
	Prereqs       bool   `json:"prereqs"`
	NoDebugInfo   bool   `json:"noDebugInfo"`
	SkipEditor    bool   `json:"skipEditor"` // cook with the editor as it is built
	Extra         string `json:"extra"`
}

// DefaultOutput is where a package goes: Saved is in no repository.
const DefaultOutput = "Saved/Packaged"

// OutputDir is where a package with these options goes.
func (p *Project) OutputDir(o PackageOptions) string {
	out := strings.TrimSpace(o.Output)
	if out == "" {
		out = DefaultOutput
	}
	if !filepath.IsAbs(out) {
		out = filepath.Join(p.Dir, filepath.FromSlash(out))
	}
	return out
}

// Package builds, cooks, stages and packages the game, as the Unreal
// Editor's Package Project does, with AutomationTool.
func (p *Project) Package(o PackageOptions) Command { return p.pack(runtime.GOOS, o) }

func (p *Project) pack(goos string, o PackageOptions) Command {
	if o.Platform == "" {
		o.Platform = platform(goos)
	}
	if o.Configuration == "" {
		o.Configuration = "Development"
	}
	args := []string{"BuildCookRun", "-project=" + p.File, "-noP4", "-utf8output", "-platform=" + o.Platform, "-clientconfig=" + o.Configuration}
	if o.Target != "" {
		args = append(args, "-target="+o.Target)
	}
	args = append(args, "-build", "-cook", "-stage", "-package", "-archive", "-archivedirectory="+p.OutputDir(o))
	flag := func(on bool, names ...string) {
		if on {
			args = append(args, names...)
		}
	}
	flag(o.Pak, "-pak", "-iostore", "-compressed")
	flag(o.Clean, "-clean")
	flag(o.Distribution, "-distribution")
	flag(o.Prereqs, "-prereqs")
	flag(o.NoDebugInfo, "-nodebuginfo")
	flag(o.SkipEditor, "-nocompileeditor")
	if maps := strings.FieldsFunc(o.Maps, func(r rune) bool { return strings.ContainsRune(",+; \n", r) }); len(maps) > 0 {
		args = append(args, "-map="+strings.Join(maps, "+"))
	}
	args = append(args, Split(o.Extra)...)
	return Command{Program: p.batch(goos, "RunUAT.bat", "RunUAT.sh"), Args: args, Dir: p.Dir}
}

// Generate writes what the C++ extension opens the project by: Visual
// Studio's solution on Windows, and elsewhere a compile_commands.json,
// since a Makefile says nothing of how a file compiles.
func (p *Project) Generate() Command { return p.generate(runtime.GOOS) }

func (p *Project) generate(goos string) Command {
	if p.Plugin != "" {
		return p.generatePlugin(goos)
	}
	if goos == "windows" {
		engine := "-engine"
		if p.Installed {
			engine = "-rocket"
		}
		return Command{Program: p.batch(goos, "Build.bat", ""), Args: []string{"-projectfiles", "-project=" + p.File, "-game", engine}, Dir: p.Dir}
	}
	return Command{Program: p.batch(goos, "", "RunUBT.sh"),
		Args: []string{"-mode=GenerateClangDatabase", "-project=" + p.File, "-OutputDir=" + p.Dir, p.Target("Editor"), platform(goos), "Development"}, Dir: p.Dir}
}

// Split splits arguments as they are typed: quotes group, and nothing
// else is special, so a Windows path keeps its backslashes.
func Split(s string) []string {
	var out []string
	var cur strings.Builder
	quoted, any := false, false
	for _, r := range s {
		switch {
		case r == '"':
			quoted, any = !quoted, true
		case !quoted && (r == ' ' || r == '\t' || r == '\n' || r == '\r'):
			if any {
				out = append(out, cur.String())
			}
			cur.Reset()
			any = false
		default:
			cur.WriteRune(r)
			any = true
		}
	}
	if any {
		out = append(out, cur.String())
	}
	return out
}
