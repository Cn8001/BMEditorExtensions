package render

import (
	"os/exec"
	"strconv"
	"syscall"
)

// PlantUML runs with no console window of its own. plantuml.bat runs Java
// as a child, so stopping it stops the tree.
func sysProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

func killTree(cmd *exec.Cmd) {
	kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	kill.SysProcAttr = sysProcAttr()
	if kill.Run() != nil {
		_ = cmd.Process.Kill()
	}
}
