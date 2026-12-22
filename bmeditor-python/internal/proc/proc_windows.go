package proc

import (
	"os/exec"
	"strconv"
	"syscall"
)

const createNoWindow = 0x08000000

// Group keeps a console window from opening for the command.
func Group(cmd *exec.Cmd) { Hide(cmd) }

func Hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}

// Kill ends the whole tree: a server's workers outlive a killed parent.
func Kill(cmd *exec.Cmd) {
	tk := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	Hide(tk)
	if tk.Run() != nil {
		_ = cmd.Process.Kill()
	}
}

// Interrupt has no equal without a console.
func Interrupt(*exec.Cmd) bool { return false }
