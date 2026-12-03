package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"bmeditor-c/internal/settings"
)

// picks are what the user chose in the Solution Explorer: the active
// configuration and the startup project. Like Visual Studio's .vs folder,
// they are the user's, kept by the extension, never in the project.
type picks struct {
	Configuration string `json:"configuration,omitempty"`
	Platform      string `json:"platform,omitempty"`
	Startup       string `json:"startup,omitempty"`
}

const picksFile = "picks.json"

func loadPicks(data, root string) picks {
	var p picks
	raw, err := os.ReadFile(filepath.Join(settings.Folder(data, root), picksFile))
	if err == nil {
		_ = json.Unmarshal(raw, &p)
	}
	return p
}

func (p picks) save(data, root string) error {
	dir := settings.Folder(data, root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, _ := json.MarshalIndent(p, "", "  ")
	return os.WriteFile(filepath.Join(dir, picksFile), raw, 0o644)
}

// apply puts the picks over the settings. A configuration is a CMake
// preset too: each provider reads the one it knows.
func (p picks) apply(s *settings.Settings) {
	if p.Configuration != "" {
		s.Configuration, s.Preset = p.Configuration, p.Configuration
		s.Platform = p.Platform
	}
	if p.Startup != "" {
		s.Startup = p.Startup
	}
}
