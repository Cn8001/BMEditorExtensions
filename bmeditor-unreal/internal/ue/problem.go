package ue

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Problem is a compiler's message, in the editor's shape.
type Problem struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Col      int    `json:"col"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Source   string `json:"source"`
}

var (
	// MSVC and Unreal Header Tool: C:\Game\A.cpp(12,5): error C2065: ...
	msvc = regexp.MustCompile(`^\s*(.+?)\((\d+)(?:,(\d+))?\)\s*:\s*(?i:(?:fatal )?(error|warning))\b\s*:?\s*(.+)$`)
	// clang: /Game/A.cpp:12:5: error: ...
	clang = regexp.MustCompile(`^\s*(.+?):(\d+):(\d+):\s*(?:fatal )?(error|warning):\s*(.+)$`)
)

// ParseProblem reads a line of a build's output.
func ParseProblem(line string) (Problem, bool) {
	m := msvc.FindStringSubmatch(line)
	if m == nil {
		m = clang.FindStringSubmatch(line)
	}
	if m == nil || !strings.ContainsAny(m[1], `/\`) {
		return Problem{}, false
	}
	n, _ := strconv.Atoi(m[2])
	col, _ := strconv.Atoi(m[3])
	return Problem{File: filepath.Clean(m[1]), Line: n, Col: max(col, 1), Severity: strings.ToLower(m[4]), Message: strings.TrimSpace(m[5]), Source: "Unreal"}, true
}
