// Package debug sets up the debug session of a workspace's target: which
// of the manifest's adapters, and its launch arguments. The frontend hands
// them to api.debug.start, so the editor runs no build of its own first.
package debug

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/toolchain"
)

// Launch is what api.debug.start takes.
type Launch struct {
	Adapter string         `json:"adapter"` // the manifest's debugger id: gdb or lldb
	Request string         `json:"request"`
	Args    map[string]any `json:"args"`
	Title   string         `json:"title"`
}

// ErrNoDebugger is a system with neither gdb 14+ nor lldb-dap.
var ErrNoDebugger = errors.New("no debugger was found: install gdb 14 or newer, or LLVM's lldb-dap")

// For is the launch of target, with adapter ("" picks one). The program
// must be built already.
func For(target model.Target, adapter string) (Launch, error) {
	if !target.Runnable || target.Artifact == "" {
		return Launch{}, fmt.Errorf("%s is not a program to run", target.Name)
	}
	if _, err := os.Stat(target.Artifact); err != nil {
		return Launch{}, fmt.Errorf("%s is not built: %s is missing", target.Name, target.Artifact)
	}
	if adapter == "" {
		adapter = toolchain.Debugger()
	}
	if adapter == "" {
		return Launch{}, ErrNoDebugger
	}
	cwd := target.Dir
	if cwd == "" {
		cwd = filepath.Dir(target.Artifact)
	}
	program := []string{}
	if target.Args != nil {
		program = target.Args
	}
	args := map[string]any{"program": target.Artifact, "args": program, "cwd": cwd}
	switch adapter {
	case "gdb":
		args["stopAtBeginningOfMainSubprogram"] = false
	case "lldb":
		args["stopOnEntry"] = false
	default:
		return Launch{}, fmt.Errorf("unknown debugger %q", adapter)
	}
	return Launch{Adapter: adapter, Request: "launch", Args: args, Title: target.Name}, nil
}
