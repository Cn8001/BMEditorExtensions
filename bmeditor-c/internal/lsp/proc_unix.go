//go:build !windows

package lsp

import "os/exec"

func hide(*exec.Cmd) {}
