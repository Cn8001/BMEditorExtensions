//go:build windows

package gdbdap

import (
	"errors"
	"os"
	"os/exec"
)

// run starts gdb on c-host's stdin, stdout and stderr, and exits with its
// code: Windows cannot replace a process.
func run(gdb string, args []string) error {
	cmd := exec.Command(gdb, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		os.Exit(exit.ExitCode())
	}
	return err
}
