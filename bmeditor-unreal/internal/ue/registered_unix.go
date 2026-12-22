//go:build !windows

package ue

import (
	"os"
	"path/filepath"
	"runtime"
)

func registered(association string) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	epic := filepath.Join(home, ".config", "Epic")
	if runtime.GOOS == "darwin" {
		epic = filepath.Join(home, "Library", "Application Support", "Epic")
	}
	return append(installations(filepath.Join(epic, "UnrealEngine", "Install.ini"), association),
		launcher(filepath.Join(epic, "UnrealEngineLauncher", "LauncherInstalled.dat"), association)...)
}

func allEngines() []string { return registered("") }
