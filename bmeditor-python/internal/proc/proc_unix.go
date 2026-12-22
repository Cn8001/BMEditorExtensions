//go:build !windows

package proc

import (
	"os/exec"
	"syscall"
)

// Group puts the command in a process group of its own, so Kill reaches
// what it started too.
func Group(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// Kill ends the command and everything in its group.
func Kill(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }

// Interrupt asks the group to stop, as Ctrl+C in a terminal does.
func Interrupt(cmd *exec.Cmd) bool { return syscall.Kill(-cmd.Process.Pid, syscall.SIGINT) == nil }

// Hide is for Windows' console windows.
func Hide(*exec.Cmd) {}
