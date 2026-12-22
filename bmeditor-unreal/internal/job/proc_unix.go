//go:build !windows

package job

import (
	"os/exec"
	"syscall"
)

// command is the job in a process group of its own, so Stop reaches the
// programs it starts too.
func command(bin string, args []string) *exec.Cmd {
	cmd := exec.Command(bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

func kill(cmd *exec.Cmd) { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
