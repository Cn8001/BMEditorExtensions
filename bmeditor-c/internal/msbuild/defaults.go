package msbuild

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
)

// Visual Studio's Microsoft.Cpp.Default.props and Microsoft.Cpp.props set
// what a project leaves out. They are not read (they are not there away
// from Windows, and are thousands of lines when they are); what they set
// that a build's paths and intellisense need is set here, where the project
// imports them.

// cppDefaultProps is Microsoft.Cpp.Default.props: a configuration and
// platform when none is given.
func cppDefaultProps(p props) {
	p.setDefault("Configuration", "Debug")
	p.setDefault("Platform", "Win32")
	platform := p.get("Platform")
	short := platform
	if strings.EqualFold(platform, "Win32") {
		short = "x86"
	}
	p.setDefault("PlatformShortName", short)
	p.setDefault("PlatformTarget", short)
}

// cppDefaults is Microsoft.Cpp.props: output folders and names.
func cppDefaults(p props) {
	cppDefaultProps(p)
	sep := `\`
	if strings.HasSuffix(p.get("SolutionDir"), "/") {
		sep = "/"
	}
	if strings.EqualFold(p.get("Platform"), "Win32") {
		p.setDefault("OutDir", p.get("SolutionDir")+p.get("Configuration")+sep)
		p.setDefault("IntDir", p.get("Configuration")+sep)
	} else {
		p.setDefault("OutDir", p.get("SolutionDir")+p.get("Platform")+sep+p.get("Configuration")+sep)
		p.setDefault("IntDir", p.get("Platform")+sep+p.get("Configuration")+sep)
	}
	p.setDefault("TargetName", p.get("ProjectName"))
}

// finalDefaults are what follow from the whole project: the target's
// extension and path.
func finalDefaults(p props) {
	ext := ".exe"
	switch strings.ToLower(p.get("ConfigurationType")) {
	case "dynamiclibrary":
		ext = ".dll"
	case "staticlibrary":
		ext = ".lib"
	case "utility", "makefile":
		ext = ""
	}
	p.setDefault("TargetExt", ext)
	p.setDefault("TargetName", p.get("ProjectName"))
	p.setDefault("TargetFileName", p.get("TargetName")+p.get("TargetExt"))
}

// implicitDefines are what the compiler or Visual Studio defines for the
// project's settings, which intellisense needs as it does.
func implicitDefines(p *Project) []string {
	var out []string
	switch strings.ToLower(p.Prop("CharacterSet")) {
	case "unicode":
		out = append(out, "UNICODE", "_UNICODE")
	case "multibyte":
		out = append(out, "_MBCS")
	}
	if strings.EqualFold(p.Prop("UseDebugLibraries"), "true") {
		out = append(out, "_DEBUG")
	}
	if strings.EqualFold(p.Type(), "DynamicLibrary") {
		out = append(out, "_WINDLL")
	}
	return out
}

// glob is the files under dir an MSBuild wildcard matches.
func glob(dir, pattern string) []string {
	pattern = strings.ReplaceAll(pattern, `\`, "/")
	re := globRegexp(pattern)
	root := dir
	// Walk from the pattern's fixed leading folders only.
	if i := strings.IndexAny(pattern, "*?"); i > 0 {
		if j := strings.LastIndex(pattern[:i], "/"); j > 0 {
			root = filepath.Join(dir, filepath.FromSlash(pattern[:j]))
		}
	}
	var out []string
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err == nil && re.MatchString(filepath.ToSlash(rel)) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

// globRegexp turns an MSBuild wildcard into a regexp over slash paths:
// ** is any folders, * any name part, ? one character.
func globRegexp(pattern string) *regexp.Regexp {
	pattern = strings.TrimPrefix(strings.ReplaceAll(pattern, `\`, "/"), "./")
	var b strings.Builder
	b.WriteString("(?i)^")
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '*' && i+1 < len(pattern) && pattern[i+1] == '*':
			i++
			if i+1 < len(pattern) && pattern[i+1] == '/' {
				i++
				b.WriteString("(?:.*/)?")
			} else {
				b.WriteString(".*")
			}
		case c == '*':
			b.WriteString("[^/]*")
		case c == '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.MustCompile(b.String())
}
