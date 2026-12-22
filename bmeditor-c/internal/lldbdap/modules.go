package lldbdap

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// Unreal Build Tool makes a module of each folder with a <Name>.Build.cs,
// and in an editor build a library of each module.

const buildFile = ".build.cs"

// unreal is whether dir is in an Unreal Engine project, or in the engine.
func unreal(dir string) bool {
	if !filepath.IsAbs(dir) {
		return false
	}
	for dir = filepath.Clean(dir); ; dir = filepath.Dir(dir) {
		if found, _ := filepath.Glob(filepath.Join(dir, "*.uproject")); len(found) > 0 {
			return true
		}
		if _, err := os.Stat(filepath.Join(dir, "Engine", "Build", "Build.version")); err == nil {
			return true
		}
		if filepath.Dir(dir) == dir {
			return false
		}
	}
}

// modulesIn are the modules whose *.Build.cs is in dir itself.
func modulesIn(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if name := e.Name(); !e.IsDir() && len(name) > len(buildFile) && strings.EqualFold(name[len(name)-len(buildFile):], buildFile) {
			out = append(out, name[:len(name)-len(buildFile)])
		}
	}
	return out
}

// moduleOf is the module file is in: the nearest *.Build.cs above it. A
// folder with several gives them all; none has none.
func moduleOf(file string) []string {
	if !filepath.IsAbs(file) {
		return nil
	}
	for dir := filepath.Dir(filepath.Clean(file)); ; dir = filepath.Dir(dir) {
		if m := modulesIn(dir); len(m) > 0 {
			return m
		}
		if filepath.Dir(dir) == dir {
			return nil
		}
	}
}

// projectModules are the modules of the game in root and of its plugins.
// The engine's own thousands are not listed.
func projectModules(root string) []string {
	if found, _ := filepath.Glob(filepath.Join(root, "*.uproject")); len(found) == 0 {
		return nil
	}
	var out []string
	for _, top := range []string{"Source", "Plugins"} {
		_ = filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.IsDir() {
				return nil
			}
			switch d.Name() {
			case "Intermediate", "Binaries", "Content", ".git":
				return filepath.SkipDir
			}
			out = append(out, modulesIn(path)...)
			return nil
		})
	}
	return out
}

// header is whether a file's code is compiled into whichever modules
// include it.
func header(file string) bool {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".h", ".hh", ".hpp", ".hxx", ".h++", ".inl", ".ipp", ".tpp", ".inc":
		return true
	}
	return false
}

// configured is what Unreal adds to the names of a build that is not
// Development.
var configured = regexp.MustCompile(`(?i)-(Win64|WinArm64|Linux|LinuxArm64|Mac)-(Debug|DebugGame|Development|Test|Shipping)$`)

// libraries are the names LLDB may know module by, in the build that
// program ("" when unknown) is of. LLDB passes over a name nothing loaded.
func libraries(goos, module, program string) []string {
	prefixes := []string{"UnrealEditor", "UE4Editor"}
	if program != "" { // a target of its own: MyEditor.exe loads MyEditor-Core.dll
		p := strings.TrimSuffix(configured.ReplaceAllString(strings.TrimSuffix(program, filepath.Ext(program)), ""), "-Cmd")
		if !slices.Contains(prefixes, p) {
			prefixes = append(prefixes, p)
		}
	}
	lib, ext, platform := "", ".dll", "Win64"
	switch goos {
	case "linux":
		lib, ext, platform = "lib", ".so", "Linux"
	case "darwin":
		ext, platform = ".dylib", "Mac"
	}
	var out []string
	for _, p := range prefixes {
		name := lib + p + "-" + module
		out = append(out, name+ext, name+"-"+platform+"-DebugGame"+ext, name+"-"+platform+"-Debug"+ext)
	}
	return out
}

// shlibs are the libraries to look for modules' code in, with the program,
// which has every module's in a game built as one, and the user's more.
func shlibs(modules []string, program string, more []string) []string {
	var out []string
	for _, m := range modules {
		out = append(out, libraries(runtime.GOOS, m, program)...)
		for _, x := range more {
			out = append(out, strings.ReplaceAll(x, "{module}", m))
		}
	}
	if program != "" {
		out = append(out, program)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
