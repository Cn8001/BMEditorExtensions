// Package gdbdap is the `gdb` mode of c-host: the editor's GDB debug adapter.
// It starts gdb -i dap with children.py loaded, so a variable's children are
// read when the editor asks for them, where GDB reads them all to count them
// and hangs on a std::vector that is not constructed yet.
package gdbdap

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

//go:embed children.py
var script []byte

// ErrNoGDB is a system without gdb on PATH.
var ErrNoGDB = errors.New("gdb was not found: install GDB 14 or newer and make it available on PATH")

// Run replaces c-host with gdb, the editor's debug adapter over stdin and
// stdout. extra is added after GDB's own arguments.
func Run(extra []string) error {
	gdb := toolchain.Find("", "gdb")
	if gdb == "" {
		return ErrNoGDB
	}
	path := ""
	if data, err := settings.Data(); err == nil {
		path, err = Write(filepath.Join(data, "gdb"))
		if err != nil {
			// GDB still debugs, as it did before the script.
			fmt.Fprintln(os.Stderr, "c-host gdb:", err)
		}
	}
	return run(gdb, Args(path, extra))
}

// Args are gdb's arguments: the script (none when ""), the DAP interpreter,
// then extra.
func Args(script string, extra []string) []string {
	args := []string{}
	if script != "" {
		args = append(args, "-iex", "source "+script)
	}
	args = append(args, "-i", "dap")
	return append(args, extra...)
}

// Write puts children.py in dir, unless it is there already as it is, and
// answers its path. Sessions that start together each write whole files.
func Write(dir string) (string, error) {
	path := filepath.Join(dir, "children.py")
	if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, script) {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, "children-*.py")
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(script)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return path, nil
}
