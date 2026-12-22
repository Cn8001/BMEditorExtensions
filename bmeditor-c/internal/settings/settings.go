// Package settings is the extension's settings, as the backend gets them
// from the editor and as the language server, which gets none, reads them
// back from the extension's data folder.
package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// Settings are the manifest's settings that matter outside the loose
// provider, which reads its own (compiler, includeDirs...) from Raw.
type Settings struct {
	// The project system to use: auto, msbuild, cmake, make, compdb or loose.
	System string `json:"system"`

	ClangdPath      string   `json:"clangdPath"`
	ClangdArgs      []string `json:"clangdArgs"`
	ClangTidy       bool     `json:"clangTidy"`
	HeaderInsertion string   `json:"headerInsertion"` // never or iwyu
	CompletionStyle string   `json:"completionStyle"` // detailed or bundled
	InactiveRegions bool     `json:"inactiveRegions"`
	FormatOnSave    bool     `json:"formatOnSave"`
	MSBuildPath     string   `json:"msbuildPath"`
	CMakePath       string   `json:"cmakePath"`
	// ClangdStatus is what of clangd's work the status bar shows: all,
	// file (the open files' parses), index or none.
	ClangdStatus string `json:"clangdStatus"`

	// LLDB's (internal/lldbdap).
	LLDBSymbols           string   `json:"lldbSymbols"`           // auto, ondemand or all
	LLDBModuleBreakpoints bool     `json:"lldbModuleBreakpoints"` // only in the module a file is built into
	LLDBUnknownModule     string   `json:"lldbUnknownModule"`     // search or skip
	LLDBModules           []string `json:"lldbModules"`           // more modules to look in

	// Project scope: what to open and how to build it.
	Solution      string `json:"solution"`
	Preset        string `json:"preset"`
	Configuration string `json:"configuration"`
	Platform      string `json:"platform"`
	Startup       string `json:"startupProject"`

	// Raw is every value as the editor gave it, for the loose provider.
	Raw map[string]string `json:"raw"`
}

// Defaults are the manifest's defaults.
func Defaults() Settings {
	return Settings{System: "auto", HeaderInsertion: "never", CompletionStyle: "detailed", InactiveRegions: true, ClangdStatus: "all", LLDBSymbols: "auto", LLDBModuleBreakpoints: true, LLDBUnknownModule: "search", Raw: map[string]string{}}
}

// From reads the editor's values, by key without the extension's prefix,
// over the defaults.
func From(values map[string]string) Settings {
	s := Defaults()
	str := func(key string, into *string) {
		if v, ok := values[key]; ok && strings.TrimSpace(v) != "" {
			*into = strings.TrimSpace(v)
		}
	}
	boolean := func(key string, into *bool) {
		if v, ok := values[key]; ok && v != "" {
			*into = v == "true"
		}
	}
	str("system", &s.System)
	str("clangdPath", &s.ClangdPath)
	if v := values["clangdArgs"]; strings.TrimSpace(v) != "" {
		s.ClangdArgs = List(v)
	}
	boolean("clangTidy", &s.ClangTidy)
	str("headerInsertion", &s.HeaderInsertion)
	str("completionStyle", &s.CompletionStyle)
	boolean("inactiveRegions", &s.InactiveRegions)
	boolean("formatOnSave", &s.FormatOnSave)
	str("msbuildPath", &s.MSBuildPath)
	str("cmakePath", &s.CMakePath)
	str("clangdStatus", &s.ClangdStatus)
	str("lldbSymbols", &s.LLDBSymbols)
	boolean("lldbModuleBreakpoints", &s.LLDBModuleBreakpoints)
	str("lldbUnknownModule", &s.LLDBUnknownModule)
	s.LLDBModules = List(values["lldbModules"])
	str("solution", &s.Solution)
	str("preset", &s.Preset)
	str("configuration", &s.Configuration)
	str("platform", &s.Platform)
	str("startupProject", &s.Startup)
	maps.Copy(s.Raw, values)
	return s
}

// List splits a list setting: by new lines, commas or semicolons.
func List(value string) []string {
	parts := strings.FieldsFunc(strings.ReplaceAll(value, "\r\n", "\n"), func(r rune) bool {
		return r == '\n' || r == ',' || r == ';'
	})
	out := parts[:0]
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Folder is where the extension keeps what it makes for a workspace: the
// compilation database, the settings the language server reads. Never in
// the user's project. data is bmext.ExtensionData("c").
func Folder(data, root string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(root))))
	return filepath.Join(data, "workspaces", hex.EncodeToString(sum[:8]))
}

const file = "settings.json"

// Save writes the settings for root's language server to read.
func Save(data, root string, s Settings) error {
	dir := Folder(data, root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, file+".tmp")
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, file))
}

// Load reads what Save wrote for root. Before the backend has run once, it
// falls back to the project's own settings in its .bmproj file.
func Load(data, root string) Settings {
	raw, err := os.ReadFile(filepath.Join(Folder(data, root), file))
	if err == nil {
		s := Defaults()
		if json.Unmarshal(raw, &s) == nil {
			if s.Raw == nil {
				s.Raw = map[string]string{}
			}
			return s
		}
	}
	return From(ProjectValues(root))
}

// Find is the workspace the first of dirs is in, with its settings: the
// nearest folder above it the backend has opened, or that has a project
// file. "" and the defaults when there is none.
func Find(data string, dirs ...string) (string, Settings) {
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) {
			continue
		}
		for dir = filepath.Clean(dir); ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(Folder(data, dir), file)); err == nil {
				return dir, Load(data, dir)
			}
			if found, _ := filepath.Glob(filepath.Join(dir, "*.bmproj")); len(found) > 0 {
				return dir, Load(data, dir)
			}
			if filepath.Dir(dir) == dir {
				break
			}
		}
	}
	return "", Defaults()
}

// ProjectValues are the extension's settings in root's .bmproj file, by key
// without the "c." prefix.
func ProjectValues(root string) map[string]string {
	out := map[string]string{}
	files, _ := filepath.Glob(filepath.Join(root, "*.bmproj"))
	if len(files) != 1 {
		return out
	}
	raw, err := os.ReadFile(files[0])
	if err != nil {
		return out
	}
	var p struct {
		Settings map[string]string `json:"settings"`
	}
	if json.Unmarshal(raw, &p) != nil {
		return out
	}
	for k, v := range p.Settings {
		if key, ok := strings.CutPrefix(k, "c."); ok {
			out[key] = v
		}
	}
	return out
}
