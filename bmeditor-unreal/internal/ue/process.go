package ue

import (
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// Process is a running program of Unreal's: the editor, or a game.
type Process struct {
	PID  int    `json:"pid"`
	Name string `json:"name"`
	Path string `json:"path"`
	Args string `json:"args"`
	Ours bool   `json:"ours"` // it has this project open
}

// Processes are the Unreal programs that run, this project's first.
func (p *Project) Processes() ([]Process, error) {
	all, err := processes()
	if err != nil {
		return nil, err
	}
	return p.pick(all), nil
}

var editorName = regexp.MustCompile(`(?i)^(UnrealEditor|UE4Editor)(-Cmd|-(Win64|Linux|LinuxArm64|Mac)-\w+(-Cmd)?)?$`)

func (p *Project) pick(all []Process) []Process {
	out := []Process{}
	for _, x := range all {
		x.Name = strings.TrimSuffix(base(x.Path), ".exe")
		switch {
		case editorName.MatchString(x.Name):
			x.Ours = strings.Contains(fold(x.Args), fold(filepath.Base(p.File)))
		case p.game(x):
			x.Ours = true
		default:
			continue
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Ours != out[j].Ours {
			return out[i].Ours
		}
		return out[i].PID > out[j].PID
	})
	return out
}

// game says whether x is a build of the project's game. The program at a
// package's top only starts the one in its Binaries, and has no symbols.
func (p *Project) game(x Process) bool {
	if !strings.Contains(fold(x.Path), "/binaries/") {
		return false
	}
	names := []string{p.Name}
	for _, t := range p.Targets {
		names = append(names, t.Name)
	}
	for _, n := range names {
		if strings.EqualFold(x.Name, n) || strings.HasPrefix(fold(x.Name), fold(n)+"-"+fold(Platform())+"-") {
			return true
		}
	}
	return false
}

func fold(s string) string { return strings.ToLower(strings.ReplaceAll(s, `\`, "/")) }

func base(path string) string { return path[strings.LastIndexAny(path, `/\`)+1:] }

// Launch is a debug session of the C/C++ extension, as api.debug.start
// takes it.
type Launch struct {
	Adapter string         `json:"adapter"`
	Request string         `json:"request"`
	Args    map[string]any `json:"args"`
	Title   string         `json:"title"`
}

// Attach is the session that attaches to a process. debugger is gdb or
// lldb; auto is the one the C/C++ extension would take.
func (p *Project) Attach(pid int, program, debugger string) Launch {
	if debugger != "gdb" && debugger != "lldb" {
		debugger = "lldb"
		if runtime.GOOS == "linux" && hasGDB() {
			debugger = "gdb"
		}
	}
	args := map[string]any{"pid": pid}
	if program != "" {
		args["program"] = program
	}
	if debugger == "lldb" {
		args["bmeditorWorkspace"] = p.Dir // whose settings the C/C++ extension takes
	}
	return Launch{Adapter: "c/" + debugger, Request: "attach", Args: args, Title: strings.TrimSuffix(base(program), ".exe")}
}
