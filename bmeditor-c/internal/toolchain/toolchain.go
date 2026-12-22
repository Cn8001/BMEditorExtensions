// Package toolchain finds the programs the extension runs: clangd,
// clang-format, MSBuild, CMake, make and the debuggers. A setting that
// names one wins; then PATH; then where their installers put them.
package toolchain

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	"bmeditor-c/internal/clangd"
	"bmeditor-c/internal/settings"
)

// Find is a program: the setting's path when given, else name on PATH,
// else one of the known places. "" when none is there.
func Find(setting, name string, places ...string) string {
	if setting = strings.TrimSpace(setting); setting != "" {
		if p, err := exec.LookPath(setting); err == nil {
			return p
		}
		return ""
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, p := range places {
		if matches, _ := filepath.Glob(p); len(matches) > 0 {
			return matches[len(matches)-1] // the newest version sorts last
		}
	}
	return ""
}

// Clangd is the clangd to start: the setting's, PATH's, LLVM's, else the
// one the extension installed (internal/clangd).
func Clangd(setting string) string {
	places := llvmPlaces("clangd")
	if data, err := settings.Data(); err == nil {
		places = append(places, filepath.Join(clangd.Dir(data), "clangd_*", "bin", "clangd"+exe()))
	}
	return Find(setting, "clangd", places...)
}

// ClangFormat is clang-format, next to clangd when it is not on PATH.
func ClangFormat(clangd string) string {
	if p := Find("", "clang-format", llvmPlaces("clang-format")...); p != "" {
		return p
	}
	if clangd != "" {
		next := filepath.Join(filepath.Dir(clangd), "clang-format"+exe())
		if _, err := os.Stat(next); err == nil {
			return next
		}
	}
	return ""
}

func llvmPlaces(name string) []string {
	switch runtime.GOOS {
	case "windows":
		return []string{
			filepath.Join(os.Getenv("ProgramFiles"), "LLVM", "bin", name+".exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft Visual Studio", "*", "*", "VC", "Tools", "Llvm", "x64", "bin", name+".exe"),
		}
	case "darwin":
		return []string{"/opt/homebrew/opt/llvm/bin/" + name, "/usr/local/opt/llvm/bin/" + name}
	}
	return []string{"/usr/lib/llvm-*/bin/" + name}
}

// MSBuild is Visual Studio's MSBuild, found with vswhere when it is not on
// PATH. Only Windows has one that builds C++.
func MSBuild(setting string) string {
	if runtime.GOOS != "windows" {
		return Find(setting, "msbuild")
	}
	if p := Find(setting, "msbuild"); p != "" || setting != "" {
		return p
	}
	vswhere := filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft Visual Studio", "Installer", "vswhere.exe")
	out, err := exec.Command(vswhere, "-latest", "-products", "*", "-requires", "Microsoft.Component.MSBuild", "-find", `MSBuild\**\Bin\MSBuild.exe`).Output()
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// CMake is cmake.
func CMake(setting string) string {
	places := []string{}
	if runtime.GOOS == "windows" {
		places = append(places, filepath.Join(os.Getenv("ProgramFiles"), "CMake", "bin", "cmake.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft Visual Studio", "*", "*", "Common7", "IDE", "CommonExtensions", "Microsoft", "CMake", "CMake", "bin", "cmake.exe"))
	}
	return Find(setting, "cmake", places...)
}

// Make is make: mingw32-make on Windows when there is no make.
func Make(setting string) string {
	if p := Find(setting, "make"); p != "" || setting != "" {
		return p
	}
	return Find("", "mingw32-make")
}

// Ninja is ninja, which CMake builds with when it is there.
func Ninja() string { return Find("", "ninja") }

func exe() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

var gdbVersion = regexp.MustCompile(`GNU gdb .*?(\d+)\.\d+`)

// Debugger is the debug adapter to use: gdb 14 or newer (it speaks DAP),
// else lldb-dap. It answers the manifest's debugger id, or "" with none.
func Debugger() string {
	if runtime.GOOS != "windows" {
		if gdb := Find("", "gdb"); gdb != "" {
			if out, err := exec.Command(gdb, "--version").Output(); err == nil {
				if m := gdbVersion.FindSubmatch(out); m != nil {
					if v, _ := strconv.Atoi(string(m[1])); v >= 14 {
						return "gdb"
					}
				}
			}
		}
	}
	if LLDBDAP() != "" {
		return "lldb"
	}
	return ""
}

// LLDBDAP is LLDB's debug adapter: lldb-dap, or lldb-vscode as it was
// called before LLVM 18.
func LLDBDAP() string {
	if p := Find("", "lldb-dap", llvmPlaces("lldb-dap")...); p != "" {
		return p
	}
	return Find("", "lldb-vscode")
}
