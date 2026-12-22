package job

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const createNoWindow = 0x08000000

// command is the job without a console window for it and its programs.
func command(bin string, args []string) *exec.Cmd {
	attr := &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	cmd := exec.Command(bin, args...)
	if ext := strings.ToLower(filepath.Ext(bin)); ext == ".bat" || ext == ".cmd" {
		shell := os.Getenv("ComSpec")
		if shell == "" {
			shell = "cmd.exe"
		}
		cmd = exec.Command(shell)
		attr.CmdLine = batchLine(shell, bin, args)
	}
	cmd.SysProcAttr = attr
	return cmd
}

// kill ends the whole tree: the programs a batch file starts outlive a
// killed parent on Windows.
func kill(cmd *exec.Cmd) {
	tk := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
	tk.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	if tk.Run() != nil {
		_ = cmd.Process.Kill()
	}
}
