//go:build !windows

package gdbdap

import (
	"os"
	"syscall"
)

// run becomes gdb, which keeps c-host's stdin, stdout and process: the
// editor stops the session by stopping it.
func run(gdb string, args []string) error {
	return syscall.Exec(gdb, append([]string{gdb}, args...), os.Environ())
}
