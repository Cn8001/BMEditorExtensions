//go:build !windows

package render

import (
	"os/exec"
	"syscall"
)

// The plantuml command may be a script that runs Java: PlantUML gets a
// process group of its own, and stopping it stops the whole group.
func sysProcAttr() *syscall.SysProcAttr { return procAttr() }

func killTree(cmd *exec.Cmd) {
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
		_ = cmd.Process.Kill()
	}
}
