package ue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// findEngine is the engine a project's EngineAssociation names, as Unreal's
// own version selector finds it.
func findEngine(association, project string) string {
	if association == "" {
		// A project inside an engine built from source.
		for dir := filepath.Clean(project); ; dir = filepath.Dir(dir) {
			if isEngine(dir) {
				return dir
			}
			if filepath.Dir(dir) == dir {
				return ""
			}
		}
	}
	for _, dir := range registered(association) {
		if isEngine(dir) {
			return filepath.Clean(dir)
		}
	}
	return ""
}

func isEngine(dir string) bool {
	return dir != "" && exists(filepath.Join(dir, "Engine", "Build", "BatchFiles"))
}

// engineRoot takes the engine's folder, or the Engine folder in it.
func engineRoot(dir string) string {
	for _, d := range []string{dir, filepath.Dir(filepath.Clean(dir))} {
		if isEngine(d) {
			return filepath.Clean(d)
		}
	}
	return ""
}

// installations reads Install.ini, where Linux and macOS keep the engines:
// lines of id=folder under [Installations]; association "" is every one.
func installations(ini, association string) []string {
	raw, err := os.ReadFile(ini)
	if err != nil {
		return nil
	}
	var out []string
	in := false
	for _, line := range strings.Split(string(trimBOM(raw)), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			in = strings.EqualFold(line, "[Installations]")
			continue
		}
		if id, dir, ok := strings.Cut(line, "="); in && ok && (association == "" || strings.EqualFold(strings.TrimSpace(id), association)) {
			out = append(out, strings.TrimSpace(dir))
		}
	}
	return out
}

// launcher reads the Epic Games Launcher's list of what it installed: the
// app of engine 5.8 is UE_5.8. association "" is every engine.
func launcher(dat, association string) []string {
	raw, err := os.ReadFile(dat)
	if err != nil {
		return nil
	}
	var list struct {
		InstallationList []struct{ InstallLocation, AppName string }
	}
	if json.Unmarshal(trimBOM(raw), &list) != nil {
		return nil
	}
	var out []string
	for _, i := range list.InstallationList {
		if strings.EqualFold(i.AppName, "UE_"+association) || association == "" && strings.HasPrefix(i.AppName, "UE_") {
			out = append(out, i.InstallLocation)
		}
	}
	return out
}

func version(engine string) string {
	raw, err := os.ReadFile(filepath.Join(engine, "Engine", "Build", "Build.version"))
	if err != nil {
		return ""
	}
	var v struct{ MajorVersion, MinorVersion, PatchVersion int }
	if json.Unmarshal(trimBOM(raw), &v) != nil || v.MajorVersion == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d", v.MajorVersion, v.MinorVersion, v.PatchVersion)
}

// Platform is this system's name in Unreal.
func Platform() string { return platform(runtime.GOOS) }

func platform(goos string) string {
	switch goos {
	case "windows":
		return "Win64"
	case "darwin":
		return "Mac"
	}
	return "Linux"
}

// EditorProgram is the engine's editor.
func (p *Project) EditorProgram() string { return p.editorProgram(runtime.GOOS) }

func (p *Project) editorProgram(goos string) string {
	name := "UnrealEditor"
	if strings.HasPrefix(p.Version, "4.") {
		name = "UE4Editor"
	}
	bin := filepath.Join(p.Engine, "Engine", "Binaries", platform(goos))
	switch goos {
	case "windows":
		return filepath.Join(bin, name+".exe")
	case "darwin":
		return filepath.Join(bin, name+".app", "Contents", "MacOS", name)
	}
	return filepath.Join(bin, name)
}
