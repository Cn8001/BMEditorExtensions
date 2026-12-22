// Package lldbdap is the `lldb` mode of c-host: the editor's LLDB debug
// adapter. It runs lldb-dap and passes the protocol through, except in
// Unreal Engine projects, whose hundreds of modules have tens of gigabytes
// of debug symbols. LLDB reads all of them to find a file:line breakpoint,
// so there it is told to read symbols on demand, and a breakpoint is looked
// for only in the module its file is built into (modules.go).
//
// The protocol's setBreakpoints has no field for a module, so relay.go sets
// those breakpoints with LLDB's own command instead. The command names them
// "dap", the name lldb-dap gives its own, so it reports their hits and
// changes as it does for those.
package lldbdap

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"time"

	"bmeditor-c/internal/frame"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

// ErrNoLLDB is a system without lldb-dap.
var ErrNoLLDB = errors.New("lldb-dap was not found: install LLVM's lldb-dap (lldb-vscode before LLVM 18) and make it available on PATH")

// WorkspaceArg is the launch argument naming the workspace, whose settings
// the session takes. The relay takes it out before lldb-dap sees it.
const WorkspaceArg = "bmeditorWorkspace"

// Run runs lldb-dap with args as the editor's debug adapter over stdin and
// stdout, until either side ends.
func Run(args []string) error {
	bin := toolchain.LLDBDAP()
	if bin == "" {
		return ErrNoLLDB
	}
	cmd := exec.Command(bin, args...)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	r := newRelay(frame.NewWriter(os.Stdout), frame.NewWriter(in), workspace)
	go func() {
		r.readEditor(bufio.NewReaderSize(os.Stdin, 64<<10))
		// The editor has gone: lldb-dap ends with its input, and is given a
		// moment to let go of the program.
		_ = in.Close()
		time.Sleep(5 * time.Second)
		_ = cmd.Process.Kill()
	}()
	r.readAdapter(bufio.NewReaderSize(out, 64<<10))
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("lldb-dap: %w", err)
	}
	return nil
}

// workspace is the folder a session debugs in, with its settings: the
// launch's own, else the one around the first of dirs that is in one.
func workspace(named string, dirs ...string) (string, settings.Settings) {
	data, err := settings.Data()
	if err != nil {
		return named, settings.Defaults()
	}
	if named != "" {
		return named, settings.Load(data, named)
	}
	if wd, err := os.Getwd(); err == nil {
		dirs = append(dirs, wd)
	}
	return settings.Find(data, dirs...)
}
