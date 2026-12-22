package ue

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

const query = `[Console]::OutputEncoding = [Text.Encoding]::UTF8; ` +
	`@(Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath } | Select-Object ProcessId, ExecutablePath, CommandLine) | ConvertTo-Json -Compress`

func processes() ([]Process, error) {
	out, err := quiet(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", query)).Output()
	if err != nil {
		return nil, fmt.Errorf("list the processes: %w", err)
	}
	var list []struct {
		ProcessId      int
		ExecutablePath string
		CommandLine    string
	}
	if err := json.Unmarshal(trimBOM(out), &list); err != nil {
		return nil, fmt.Errorf("list the processes: %w", err)
	}
	var all []Process
	for _, x := range list {
		all = append(all, Process{PID: x.ProcessId, Path: x.ExecutablePath, Args: x.CommandLine})
	}
	return all, nil
}

func hasGDB() bool { return false }

// AttachHelp is what stops a debugger from attaching here, "" when nothing.
func AttachHelp() string { return "" }

// Detach starts a program that outlives the editor.
func Detach(program string, args ...string) error {
	cmd := exec.Command(program, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x00000008 | syscall.CREATE_NEW_PROCESS_GROUP} // DETACHED_PROCESS
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// Reveal shows a folder in the system's file manager.
func Reveal(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	return Detach("explorer.exe", strings.ReplaceAll(dir, "/", `\`))
}
