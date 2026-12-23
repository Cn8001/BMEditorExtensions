package lsp

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"

	"bmeditor-python/internal/settings"
)

//go:embed level.cjs
var levelScript []byte

// leveled is basedpyright's environment, with the script that gives it the
// level of the setting where the project's configuration names none. The
// script is kept in dir, the servers' own folder. Without it basedpyright
// works all the same, only stricter there.
func (c config) leveled(dir string) []string {
	env := os.Environ()
	script := filepath.Join(dir, "bmeditor-level.cjs")
	if c.Root == "" || settings.WriteFile(script, levelScript) != nil {
		return env
	}
	// Node takes a backslash in quotes for an escape.
	options := strings.TrimSpace(os.Getenv("NODE_OPTIONS") + ` --require "` + filepath.ToSlash(script) + `"`)
	env = append(env, "NODE_OPTIONS="+options, "BMEDITOR_PYTHON_ROOT="+c.Root, "BMEDITOR_PYTHON_LEVEL="+c.TypeChecking)
	if c.LevelPicked {
		env = append(env, "BMEDITOR_PYTHON_FORCE=1")
	}
	return env
}
