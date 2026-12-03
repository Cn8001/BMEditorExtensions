package debug

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
)

func built(t *testing.T) model.Target {
	t.Helper()
	dir := t.TempDir()
	program := filepath.Join(dir, "bin", "viewer")
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(program, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	return model.Target{ID: "viewer", Name: "viewer", Artifact: program, Dir: dir, Args: []string{"--fast"}, Runnable: true}
}

func TestFor_LaunchArgumentsPerAdapter(t *testing.T) {
	// Arrange
	target := built(t)

	// Act
	gdb, err1 := For(target, "gdb")
	lldb, err2 := For(target, "lldb")

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	want := map[string]any{"program": target.Artifact, "args": []string{"--fast"}, "cwd": target.Dir, "stopAtBeginningOfMainSubprogram": false}
	if !reflect.DeepEqual(gdb.Args, want) || gdb.Request != "launch" || gdb.Title != "viewer" {
		t.Fatalf("gdb %+v", gdb)
	}
	if lldb.Args["stopOnEntry"] != false || lldb.Adapter != "lldb" {
		t.Fatalf("lldb %+v", lldb)
	}
}

func TestFor_TheProgramDirWhenTheTargetHasNone(t *testing.T) {
	// Arrange
	target := built(t)
	target.Dir, target.Args = "", nil

	// Act
	l, err := For(target, "gdb")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if l.Args["cwd"] != filepath.Dir(target.Artifact) || !reflect.DeepEqual(l.Args["args"], []string{}) {
		t.Fatalf("args %+v", l.Args)
	}
}

func TestFor_RefusesWhatCannotRun(t *testing.T) {
	// Arrange
	lib := built(t)
	lib.Runnable = false
	missing := built(t)
	missing.Artifact += "-gone"

	// Act
	_, notProgram := For(lib, "gdb")
	_, notBuilt := For(missing, "gdb")
	_, unknown := For(built(t), "vsdbg")

	// Assert
	if notProgram == nil || notBuilt == nil || !strings.Contains(notBuilt.Error(), "not built") || unknown == nil {
		t.Fatalf("errors %v / %v / %v", notProgram, notBuilt, unknown)
	}
}
