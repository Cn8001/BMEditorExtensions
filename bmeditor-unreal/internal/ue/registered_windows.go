package ue

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
)

const createNoWindow = 0x08000000

func quiet(cmd *exec.Cmd) *exec.Cmd {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return cmd
}

// registered are the folders the registry and the launcher have for an
// engine: one built from source is the user's, one installed the machine's.
func registered(association string) []string {
	var out []string
	add := func(key, value string) {
		if v := regValue(key, value); v != "" {
			out = append(out, v)
		}
	}
	add(`HKCU\Software\Epic Games\Unreal Engine\Builds`, association)
	add(`HKLM\SOFTWARE\EpicGames\Unreal Engine\`+association, "InstalledDirectory")
	return append(out, launcher(launcherList(), association)...)
}

func launcherList() string {
	return filepath.Join(os.Getenv("ProgramData"), "Epic", "UnrealEngineLauncher", "LauncherInstalled.dat")
}

// allEngines are the installed ones first, which build a plugin at once,
// then those built from source.
func allEngines() []string {
	out := launcher(launcherList(), "")
	raw, err := quiet(exec.Command("reg", "query", `HKCU\Software\Epic Games\Unreal Engine\Builds`)).Output()
	if err != nil {
		return out
	}
	for _, m := range regLine.FindAllSubmatch(raw, -1) {
		out = append(out, string(m[1]))
	}
	return out
}

var regLine = regexp.MustCompile(`(?m)\sREG_(?:EXPAND_)?SZ\s+(.+?)\r?$`)

func regValue(key, value string) string {
	out, err := quiet(exec.Command("reg", "query", key, "/v", value)).Output()
	if err != nil {
		return ""
	}
	if m := regLine.FindSubmatch(out); m != nil {
		return string(m[1])
	}
	return ""
}
