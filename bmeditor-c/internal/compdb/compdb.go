// Package compdb writes the compilation database clangd reads, in the
// extension's data folder rather than the user's project, and turns a
// neutral model.Unit into a command line in the compiler's style.
package compdb

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"bmeditor-c/internal/model"
)

// Style is a compiler's command-line style.
type Style string

const (
	GNU  Style = "gnu"  // gcc, clang: -I, -D, -std=
	MSVC Style = "msvc" // cl, clang-cl: /I, /D, /std:
)

// Name is the database's file name, which clangd looks for.
const Name = "compile_commands.json"

// Render is the command for a unit. compiler is used when the unit names
// none; for MSVC it should be cl.exe or clang-cl, which tells clangd the
// style.
func Render(u model.Unit, style Style, compiler string) model.Command {
	if u.Compiler != "" {
		compiler = u.Compiler
	}
	if style == MSVC {
		return model.Command{Directory: u.Dir, File: u.File, Arguments: msvc(u, compiler)}
	}
	return model.Command{Directory: u.Dir, File: u.File, Arguments: gnu(u, compiler)}
}

// Host is the compiler of a GNU unit that names none. Away from Windows
// it is gcc where there is one: clangd asks it (--query-driver) where its
// C++ library is. clang's own guess takes the newest GCC folder, which on
// Ubuntu is often one without C++ headers (libgcc-14 without
// libstdc++-14-dev), and then <string> is not found.
var Host = func(lang model.Lang) string {
	gcc, clang := "g++", "clang++"
	if lang == model.C {
		gcc, clang = "gcc", "clang"
	}
	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath(gcc); err == nil {
			return gcc
		}
	}
	return clang
}

func gnu(u model.Unit, compiler string) []string {
	if compiler == "" {
		compiler = Host(u.Lang)
	}
	lang := string(u.Lang)
	if u.Header {
		lang += "-header"
	}
	args := []string{compiler, "-x", lang}
	if std := gnuStandard(u.Standard); std != "" {
		args = append(args, "-std="+std)
	}
	for _, d := range u.Defines {
		args = append(args, "-D"+d)
	}
	for _, d := range u.Undefs {
		args = append(args, "-U"+d)
	}
	for _, i := range u.Includes {
		args = append(args, "-I"+i)
	}
	for _, i := range u.System {
		args = append(args, "-isystem", i)
	}
	for _, f := range u.Forced {
		args = append(args, "-include", f)
	}
	args = append(args, u.Extra...)
	return append(args, "-c", u.File)
}

func msvc(u model.Unit, compiler string) []string {
	if compiler == "" {
		compiler = "clang-cl"
	}
	args := []string{compiler, "--driver-mode=cl"}
	if u.Lang == model.C {
		args = append(args, "/TC")
	} else {
		args = append(args, "/TP")
	}
	if std := msvcStandard(u.Standard); std != "" {
		args = append(args, "/std:"+std)
	}
	for _, d := range u.Defines {
		args = append(args, "/D"+d)
	}
	for _, d := range u.Undefs {
		args = append(args, "/U"+d)
	}
	for _, i := range u.Includes {
		args = append(args, "/I"+i)
	}
	for _, i := range u.System {
		args = append(args, "/imsvc"+i)
	}
	for _, f := range u.Forced {
		args = append(args, "/FI"+f)
	}
	args = append(args, u.Extra...)
	return append(args, "/c", u.File)
}

// gnuStandard spells a standard for -std=: c++latest is the newest clang
// knows.
func gnuStandard(std string) string {
	std = strings.ToLower(std)
	switch std {
	case "":
		return ""
	case "c++latest":
		return "c++2c"
	case "clatest":
		return "c2x"
	}
	return std
}

// msvcStandard spells a standard for /std:, which knows fewer of them.
func msvcStandard(std string) string {
	std = strings.ToLower(std)
	switch std {
	case "", "c++98", "c++03", "c++11":
		return ""
	case "c++23", "c++26", "c++2c", "c++2b":
		return "c++latest"
	case "c99", "c89", "c90":
		return ""
	case "c23", "c2x", "clatest":
		return "clatest"
	}
	return std
}

// Write puts the commands in dir/compile_commands.json, and leaves the file
// alone when it would not change, so clangd does not reload for nothing.
// It answers whether the file changed. Long commands' flags go in response
// files beside it (rsp.go).
func Write(dir string, cmds []model.Command) (bool, error) {
	if cmds == nil {
		cmds = []model.Command{}
	}
	cmds, files := factor(dir, cmds)
	if err := writeFlags(dir, files); err != nil {
		return false, err
	}
	raw, err := json.MarshalIndent(cmds, "", "  ")
	if err != nil {
		return false, err
	}
	raw = append(raw, '\n')
	path := filepath.Join(dir, Name)
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, raw) {
		return false, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return false, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return false, err
	}
	return true, os.Rename(tmp, path)
}

// Read reads a database Write wrote, or one a build system wrote.
func Read(path string) ([]model.Command, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cmds []struct {
		model.Command
		Cmd string `json:"command"`
	}
	if err := json.Unmarshal(raw, &cmds); err != nil {
		return nil, err
	}
	out := make([]model.Command, 0, len(cmds))
	for _, c := range cmds {
		if len(c.Arguments) == 0 && c.Cmd != "" {
			c.Arguments = SplitCommand(c.Cmd)
		}
		out = append(out, c.Command)
	}
	return out, nil
}

// SplitCommand splits a command line as a POSIX shell does, for the
// "command" form of a database entry and CMake's flag fragments: quotes
// group, and a backslash escapes a space, a quote or a backslash, so a
// Windows path (C:\src\a.cpp) keeps its own.
func SplitCommand(s string) []string {
	var (
		out   []string
		cur   strings.Builder
		in    bool
		quote rune
	)
	flush := func() {
		if in {
			out = append(out, cur.String())
			cur.Reset()
			in = false
		}
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && quote == '"' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\') {
				i++
				cur.WriteRune(rs[i])
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == '\\' && i+1 < len(rs) && strings.ContainsRune(` "'\\`, rs[i+1]):
			i++
			cur.WriteRune(rs[i])
			in = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			flush()
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	flush()
	return out
}

// Compilers are the distinct compilers the commands run, by absolute path:
// clangd's --query-driver lets it ask them for their system headers.
func Compilers(cmds []model.Command) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range cmds {
		if len(c.Arguments) == 0 {
			continue
		}
		bin := c.Arguments[0]
		if !filepath.IsAbs(bin) || seen[bin] {
			continue
		}
		seen[bin] = true
		out = append(out, bin)
	}
	return out
}
