//go:build !windows

package build

import (
	"os/exec"
	"syscall"
)

// group puts the command in a process group of its own, so Stop reaches
// what it started too: make's compilers, a program's children.
func group(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

func kill(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
