package lsp

import (
	"os/exec"
	"syscall"
)

// hide keeps a console window from opening for clangd.
func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
