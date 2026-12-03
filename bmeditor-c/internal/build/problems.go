package build

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Problem is an error or warning a build printed, in the shape the editor's
// Problems panel takes. File is empty for one no source file owns (a
// linker error out of make).
type Problem struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity string `json:"severity"` // error, warning, info
	Message  string `json:"message"`
	Source   string `json:"source,omitempty"`
}

var (
	// gcc and clang: main.c:3:5: error: ..., main.c:3: warning: ...
	gccLine = regexp.MustCompile(`^(.+?):(\d+):(?:(\d+):)?\s+(fatal error|error|warning|note):\s+(.*)$`)
	// ld: main.c:(.text+0x9): undefined reference to `f'
	ldLine = regexp.MustCompile(`^(?:.*?ld(?:\.\w+)?(?:\.exe)?: )?(.+?):\(\.\w[^)]*\): (undefined reference to .*|multiple definition of .*)$`)
	// cl and MSBuild: C:\p\main.cpp(12,5): error C2065: msg [C:\p\Game.vcxproj]
	msvcLine = regexp.MustCompile(`^\s*(?:\d+>)?(.+?)\((\d+)(?:,(\d+))?(?:-\d+)?\)\s*:\s+(fatal error|error|warning|note)\s+([A-Z]+\d+)?\s*:\s*(.*)$`)
	// MSBuild and link without a line: main.obj : error LNK2019: msg [Game.vcxproj]
	msvcBare = regexp.MustCompile(`^\s*(?:\d+>)?(.+?)\s+:\s+(fatal error|error|warning)\s+([A-Z]+\d+)\s*:\s*(.*)$`)
	project  = regexp.MustCompile(`\s+\[([^\]]+\.(?:vcxproj|sln|proj|targets|props))\]$`)
	// CMake Error at CMakeLists.txt:5 (add_executable):
	cmakeAt = regexp.MustCompile(`^CMake (Error|Warning|Deprecation Warning)(?: \(dev\))? at (.+?):(\d+) \(.*\):?$`)
	// CMake Error: msg, CMake Error in CMakeLists.txt:
	cmakeBare = regexp.MustCompile(`^CMake (Error|Warning)(?: \(dev\))?(?: in (.+?))?:\s*(.*)$`)
	// make: Entering directory '/w/lib'
	makeDir = regexp.MustCompile(`^\S*make(?:\[\d+\])?: (Entering|Leaving) directory ['` + "`" + `"](.*)['"]$`)
)

// Parser reads a build's lines as problems. A CMake or MSBuild build prints
// the compiler's lines too, so every form is read whatever ran.
type Parser struct {
	dir    string // relative paths are from here
	dirs   []string
	source string
	seen   map[string]bool
	cmake  *Problem // a CMake message still reading its indented lines
}

// NewParser reads lines of a command run in dir. source labels its
// problems.
func NewParser(dir, source string) *Parser {
	return &Parser{dir: dir, source: source, seen: map[string]bool{}}
}

// Line reads one line, and gives the problems it ends: none, mostly. A
// problem the build printed before (a header's warning in each file that
// includes it) is given once.
func (p *Parser) Line(text string) []Problem {
	text = strings.TrimRight(text, "\r")
	if p.cmake != nil {
		// Its message is the indented lines after it, blank ones between.
		if strings.HasPrefix(text, "  ") || strings.TrimSpace(text) == "" {
			if t := strings.TrimSpace(text); t != "" {
				p.cmake.Message = strings.TrimSpace(p.cmake.Message + " " + t)
			}
			return nil
		}
		out := p.end()
		return append(out, p.Line(text)...)
	}
	if m := makeDir.FindStringSubmatch(text); m != nil {
		if m[1] == "Entering" {
			p.dirs = append(p.dirs, m[2])
		} else if len(p.dirs) > 0 {
			p.dirs = p.dirs[:len(p.dirs)-1]
		}
		return nil
	}
	if m := cmakeAt.FindStringSubmatch(text); m != nil {
		line, _ := strconv.Atoi(m[3])
		p.cmake = &Problem{File: p.path(m[2]), Line: line, Col: 1, Severity: severity(m[1])}
		return nil
	}
	if m := cmakeBare.FindStringSubmatch(text); m != nil {
		pr := &Problem{Severity: severity(m[1]), Message: m[3], Col: 1}
		if m[2] != "" {
			pr.File, pr.Line = p.path(m[2]), 1
		}
		if pr.Message != "" && pr.File == "" {
			return p.keep(*pr)
		}
		p.cmake = pr
		return nil
	}
	if m := msvcLine.FindStringSubmatch(text); m != nil && !strings.Contains(m[1], ": ") {
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		msg := project.ReplaceAllString(m[6], "")
		if m[5] != "" {
			msg = m[5] + ": " + msg
		}
		return p.keep(Problem{File: p.path(m[1]), Line: line, Col: max(col, 1), Severity: severity(m[4]), Message: msg})
	}
	if m := msvcBare.FindStringSubmatch(text); m != nil {
		pr := Problem{Line: 1, Col: 1, Severity: severity(m[2]), Message: m[3] + ": " + project.ReplaceAllString(m[4], "")}
		// A link error belongs to its project, which MSBuild names at the end.
		if proj := project.FindStringSubmatch(m[4]); proj != nil {
			pr.File = p.path(proj[1])
		} else if !linkerInput(m[1]) {
			pr.File = p.path(m[1])
		}
		if pr.File == "" {
			pr.Line, pr.Col = 0, 0
		}
		return p.keep(pr)
	}
	if m := gccLine.FindStringSubmatch(text); m != nil {
		line, _ := strconv.Atoi(m[2])
		col, _ := strconv.Atoi(m[3])
		return p.keep(Problem{File: p.path(m[1]), Line: line, Col: max(col, 1), Severity: severity(m[4]), Message: m[5]})
	}
	if m := ldLine.FindStringSubmatch(text); m != nil {
		pr := Problem{Severity: "error", Message: m[2]}
		if !linkerInput(m[1]) {
			pr.File, pr.Line, pr.Col = p.path(m[1]), 1, 1
		}
		return p.keep(pr)
	}
	return nil
}

// Flush ends what the last lines left open.
func (p *Parser) Flush() []Problem {
	if p.cmake != nil {
		return p.end()
	}
	return nil
}

func (p *Parser) end() []Problem {
	pr := *p.cmake
	p.cmake = nil
	if pr.Message == "" {
		return nil
	}
	return p.keep(pr)
}

func (p *Parser) keep(pr Problem) []Problem {
	pr.Source = p.source
	key := fmt.Sprintf("%s:%d:%d:%s:%s", pr.File, pr.Line, pr.Col, pr.Severity, pr.Message)
	if p.seen[key] {
		return nil
	}
	p.seen[key] = true
	return []Problem{pr}
}

// path makes a printed path absolute: from the folder make entered, else
// the command's.
func (p *Parser) path(s string) string {
	s = strings.TrimSpace(s)
	if isAbs(s) {
		return filepath.Clean(s)
	}
	dir := p.dir
	if len(p.dirs) > 0 {
		dir = p.dirs[len(p.dirs)-1]
	}
	return filepath.Join(dir, filepath.FromSlash(s))
}

// isAbs knows a Windows path anywhere: MSBuild's output read in a test.
func isAbs(s string) bool {
	if filepath.IsAbs(s) {
		return true
	}
	return len(s) > 2 && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

// linkerInput is a name a linker error points at that is no source: an
// object, a library, the linker itself.
func linkerInput(s string) bool {
	s, _, _ = strings.Cut(s, "(") // an archive's member: lib.a(x.o)
	switch strings.ToLower(filepath.Ext(s)) {
	case ".o", ".obj", ".a", ".lib", ".so", ".dll", ".exe":
		return true
	}
	base := strings.ToUpper(filepath.Base(strings.TrimSpace(s)))
	return base == "LINK" || base == "LD" || strings.HasPrefix(base, "COLLECT2")
}

func severity(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "error"):
		return "error"
	case strings.Contains(s, "warning"):
		return "warning"
	}
	return "info"
}
