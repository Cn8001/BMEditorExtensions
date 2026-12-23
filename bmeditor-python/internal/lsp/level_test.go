package lsp

import (
	"path/filepath"
	"strings"
	"testing"

	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/testkit"
)

const untyped = `import requests_missing

def load(path, data):
    for i in data:
        print(i["a"].foo, requests_missing, path)
    return data[0]
`

// What a level reports is basedpyright's; the test is whose level it uses.
func TestWhoseLevel(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		file, text string
		level      string
		picked     bool
		asks       bool // for types
		missing    bool // imports
	}{
		"no configuration":        {"", "", "basic", false, false, true},
		"one without a level":     {"pyproject.toml", "[project]\nname = 'x'\n\n[tool.pyright]\nvenvPath = '.'\nvenv = '.venv'\n", "basic", false, false, true},
		"json without a level":    {"pyrightconfig.json", "// mine\n{\n  // \"typeCheckingMode\": \"strict\"\n  \"venv\": \".venv\", \"venvPath\": \".\"\n}\n", "basic", false, false, true},
		"empty json":              {"pyrightconfig.json", "{}", "basic", false, false, true},
		"the project's own level": {"pyproject.toml", "[tool.basedpyright]\ntypeCheckingMode = 'strict'\n", "basic", false, true, true},
		"the project's own rule":  {"pyproject.toml", "[tool.basedpyright]\nreportMissingParameterType = 'error'\n", "basic", false, true, true},
		"picked over the file":    {"pyproject.toml", "[tool.basedpyright]\ntypeCheckingMode = 'strict'\n", "basic", true, false, true},
		"picked over the json":    {"pyrightconfig.json", "{\"typeCheckingMode\": \"strict\"}", "basic", true, false, true},
	} {
		t.Run(name, func(t *testing.T) {
			root, o := real(t, func(s *settings.Settings) { s.TypeChecking, s.LevelPicked = c.level, c.picked })
			if c.file != "" {
				testkit.Write(t, root, map[string]string{c.file: c.text})
			}
			e := connect(t, root, o)
			e.open("file://"+filepath.ToSlash(filepath.Join(root, "a.py")), untyped)
			got := string(e.wait("the diagnostics", func(m message) bool {
				return m.Method == "textDocument/publishDiagnostics" && strings.Contains(string(m.Params), "basedpyright")
			}).Params)
			if strings.Contains(got, "reportMissingImports") != c.missing || strings.Contains(got, "reportMissingParameterType") != c.asks {
				t.Errorf("got %s", got)
			}
			if !c.asks && (strings.Contains(got, "reportAny") || strings.Contains(got, "reportUnknown")) {
				t.Errorf("asks for types: %s", got)
			}
		})
	}
}
