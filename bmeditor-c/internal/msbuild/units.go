package msbuild

import (
	"path/filepath"
	"regexp"
	"strings"

	"bmeditor-c/internal/model"
)

// Units are how the project's sources compile in its configuration, for
// the compilation database. msvc keeps cl's own options; away from MSVC
// only the GNU-style ones (-D, -I...) are kept and cl's are left out.
func (p *Project) Units(msvc bool) []model.Unit {
	var out []model.Unit
	for _, it := range p.Items {
		if !strings.EqualFold(it.Type, "ClCompile") || strings.EqualFold(it.Meta("ExcludedFromBuild"), "true") {
			continue
		}
		out = append(out, p.unit(it, msvc))
	}
	return out
}

func (p *Project) unit(it *Item, msvc bool) model.Unit {
	u := model.Unit{File: it.Path, Dir: p.Dir, Lang: model.Cpp}
	switch {
	case strings.EqualFold(it.Meta("CompileAs"), "CompileAsC"):
		u.Lang = model.C
	case strings.EqualFold(it.Meta("CompileAs"), "CompileAsCpp"):
	case strings.EqualFold(filepath.Ext(it.Path), ".c"):
		u.Lang = model.C
	}
	options := it.Meta("AdditionalOptions")
	if p.NMake() {
		// Unreal's projects say it all in NMake properties.
		u.Defines = values(p.Prop("NMakePreprocessorDefinitions"))
		u.Includes = p.dirs(p.Prop("NMakeIncludeSearchPath"))
		u.Forced = p.files(p.Prop("NMakeForcedIncludes"))
		options = p.Prop("AdditionalOptions") + " " + options
	}
	u.Defines = append(u.Defines, values(it.Meta("PreprocessorDefinitions"))...)
	u.Defines = append(u.Defines, implicitDefines(p)...)
	u.Undefs = values(it.Meta("UndefinePreprocessorDefinitions"))
	u.Includes = append(u.Includes, p.dirs(it.Meta("AdditionalIncludeDirectories"))...)
	u.Includes = append(u.Includes, p.dirs(p.Prop("IncludePath"))...)
	u.System = p.dirs(p.Prop("ExternalIncludePath"))
	u.Forced = append(u.Forced, p.files(it.Meta("ForcedIncludeFiles"))...)
	if u.Lang == model.C {
		u.Standard = cStandard(it.Meta("LanguageStandard_C"))
	} else {
		u.Standard = cppStandard(it.Meta("LanguageStandard"))
	}
	std, extra := additionalOptions(options, msvc)
	if std != "" {
		u.Standard = std
	}
	u.Extra = extra
	return u
}

// values are a semicolon list with what expanded to nothing, or to an
// unfilled %(Name), left out.
func values(s string) []string {
	var out []string
	for _, v := range list(s) {
		if !strings.HasPrefix(v, "%(") {
			out = append(out, v)
		}
	}
	return out
}

func (p *Project) dirs(s string) []string {
	var out []string
	for _, v := range values(s) {
		out = append(out, p.abs(v))
	}
	return out
}

func (p *Project) files(s string) []string {
	var out []string
	for _, v := range values(s) {
		// A forced include is looked up like an #include: the project's
		// folder first.
		out = append(out, p.abs(v))
	}
	return out
}

var (
	msvcStd = regexp.MustCompile(`^[/-]std:(c\+\+\w+|c\w+)$`)
	gnuStd  = regexp.MustCompile(`^-std=(\S+)$`)
)

// additionalOptions reads AdditionalOptions: the language standard it sets, and the
// rest as the compiler takes them. Without MSVC, cl's /options are left
// out, -options kept. Options about the build's own files (precompiled
// headers, outputs) are left out: clangd has none of them.
func additionalOptions(s string, msvc bool) (string, []string) {
	std := ""
	var extra []string
	fields := splitOptions(s)
	for i := 0; i < len(fields); i++ {
		f := fields[i]
		if f == "-include-pch" {
			i++ // and its file
			continue
		}
		if strings.HasPrefix(f, "%(") || buildOnly(f) {
			continue
		}
		if m := msvcStd.FindStringSubmatch(f); m != nil {
			std = m[1]
			continue
		}
		if m := gnuStd.FindStringSubmatch(f); m != nil {
			std = m[1]
			continue
		}
		if msvc && strings.EqualFold(f, "/Zc:preprocessor") {
			extra = append(extra, conforming...)
			continue
		}
		if msvc || strings.HasPrefix(f, "-") {
			extra = append(extra, f)
		}
	}
	return std, extra
}

// conforming stands for /Zc:preprocessor, which clang-cl takes and
// ignores: its preprocessor stays MSVC's traditional one and says so
// (_MSVC_TRADITIONAL=1). Unreal builds with the conforming one, and its
// macros for the traditional one paste tokens clang refuses, so every
// file of a game failed in the engine's headers. As cl does under
// /Zc:preprocessor, the conforming macros are picked, and a paste only
// the traditional preprocessor allows is no error.
var conforming = []string{"/D_MSVC_TRADITIONAL=0", "-Wno-invalid-token-paste"}

// splitOptions splits options as cl reads its command line: spaces
// separate, double quotes group and go, a backslash is a backslash.
// Unreal writes /Yu"C:\Users\me\Unreal Projects\Game\...\SharedPCH.h".
func splitOptions(s string) []string {
	var (
		out    []string
		cur    strings.Builder
		in     bool
		quoted bool
	)
	for _, r := range s {
		switch {
		case r == '"':
			quoted, in = !quoted, true
		case !quoted && (r == ' ' || r == '\t' || r == '\n' || r == '\r'):
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// buildOnly is an option about the build's own files: a precompiled
// header to make or use (its header stays, as a forced include), an
// output, a log of the build.
func buildOnly(f string) bool {
	if len(f) < 2 || (f[0] != '/' && f[0] != '-') {
		return false
	}
	name := f[1:]
	for _, p := range []string{"Yu", "Yc", "Yl", "Y-", "Fp", "Fo", "Fd", "Fa", "Fe", "FS", "MP", "Gm", "Zi", "ZI", "Z7", "showIncludes", "sourceDependencies"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// cppStandard is LanguageStandard as a standard's name.
func cppStandard(s string) string {
	switch strings.ToLower(s) {
	case "stdcpp14":
		return "c++14"
	case "stdcpp17":
		return "c++17"
	case "stdcpp20":
		return "c++20"
	case "stdcpp23":
		return "c++23"
	case "stdcpplatest":
		return "c++latest"
	}
	return ""
}

// cStandard is LanguageStandard_C as a standard's name.
func cStandard(s string) string {
	switch strings.ToLower(s) {
	case "stdc11":
		return "c11"
	case "stdc17":
		return "c17"
	case "stdclatest":
		return "clatest"
	}
	return ""
}
