// Package cmake is the provider for CMake projects: configurations are the
// configure presets of CMakePresets.json (or the build types, without
// one), the project is configured with the File API asked for its code
// model, and targets, sources and their compile groups come from its reply.
package cmake

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Preset is a configure preset, with what it inherits filled in.
type Preset struct {
	Name        string
	DisplayName string
	Generator   string
	BinaryDir   string // absolute, macros expanded
	BuildType   string // CMAKE_BUILD_TYPE, when it sets one
	Cache       map[string]string
}

type rawPreset struct {
	Name        string          `json:"name"`
	DisplayName string          `json:"displayName"`
	Hidden      bool            `json:"hidden"`
	Inherits    json.RawMessage `json:"inherits"`
	Generator   string          `json:"generator"`
	BinaryDir   string          `json:"binaryDir"`
	Cache       map[string]any  `json:"cacheVariables"`
	Condition   json.RawMessage `json:"condition"`
}

type presetsFile struct {
	Configure []rawPreset `json:"configurePresets"`
}

// Presets are the visible configure presets of CMakePresets.json and
// CMakeUserPresets.json, in their order.
func Presets(root string) []Preset {
	var all []rawPreset
	for _, name := range []string{"CMakePresets.json", "CMakeUserPresets.json"} {
		raw, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			continue
		}
		var f presetsFile
		if json.Unmarshal(raw, &f) == nil {
			all = append(all, f.Configure...)
		}
	}
	byName := map[string]rawPreset{}
	for _, p := range all {
		byName[p.Name] = p
	}
	var out []Preset
	for _, p := range all {
		if p.Hidden || !applies(p.Condition) {
			continue
		}
		out = append(out, resolvePreset(root, p, byName))
	}
	return out
}

// applies reads a preset's condition as far as the host system: a preset
// for another system is left out.
func applies(raw json.RawMessage) bool {
	var c struct {
		Type string `json:"type"`
		LHS  string `json:"lhs"`
		RHS  string `json:"rhs"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &c) != nil || (c.Type != "equals" && c.Type != "notEquals") {
		return true
	}
	if c.LHS != "${hostSystemName}" && c.RHS != "${hostSystemName}" {
		return true
	}
	other := c.RHS
	if c.RHS == "${hostSystemName}" {
		other = c.LHS
	}
	equal := strings.EqualFold(other, hostSystemName())
	return equal == (c.Type == "equals")
}

func resolvePreset(root string, p rawPreset, byName map[string]rawPreset) Preset {
	out := Preset{Name: p.Name, DisplayName: p.DisplayName, Cache: map[string]string{}}
	// Parents first, so the preset's own values win; the first parent wins
	// over the later ones.
	var apply func(p rawPreset, depth int)
	apply = func(p rawPreset, depth int) {
		if depth > 16 {
			return
		}
		for _, name := range slices.Backward(inherits(p.Inherits)) {
			if parent, ok := byName[name]; ok {
				apply(parent, depth+1)
			}
		}
		if p.Generator != "" {
			out.Generator = p.Generator
		}
		if p.BinaryDir != "" {
			out.BinaryDir = p.BinaryDir
		}
		for k, v := range p.Cache {
			switch v := v.(type) {
			case string:
				out.Cache[k] = v
			case bool:
				out.Cache[k] = map[bool]string{true: "ON", false: "OFF"}[v]
			case map[string]any:
				if s, ok := v["value"].(string); ok {
					out.Cache[k] = s
				}
			}
		}
	}
	apply(p, 0)
	if out.BinaryDir == "" {
		out.BinaryDir = "${sourceDir}/build/${presetName}"
	}
	out.BinaryDir = expandMacros(out.BinaryDir, root, out)
	if !filepath.IsAbs(out.BinaryDir) {
		out.BinaryDir = filepath.Join(root, out.BinaryDir)
	}
	out.BinaryDir = filepath.Clean(out.BinaryDir)
	out.BuildType = out.Cache["CMAKE_BUILD_TYPE"]
	return out
}

func inherits(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(raw, &many)
	return many
}

var macro = regexp.MustCompile(`\$(env|penv)?\{([^}]*)\}`)

// expandMacros fills in a preset's ${...} and $env{...}.
func expandMacros(s, root string, p Preset) string {
	return macro.ReplaceAllStringFunc(s, func(m string) string {
		parts := macro.FindStringSubmatch(m)
		if parts[1] != "" {
			return os.Getenv(parts[2])
		}
		switch parts[2] {
		case "sourceDir":
			return filepath.ToSlash(root)
		case "sourceParentDir":
			return filepath.ToSlash(filepath.Dir(root))
		case "sourceDirName":
			return filepath.Base(root)
		case "presetName":
			return p.Name
		case "generator":
			return p.Generator
		case "hostSystemName":
			return hostSystemName()
		case "dollar":
			return "$"
		case "pathListSep":
			return string(os.PathListSeparator)
		}
		return ""
	})
}
