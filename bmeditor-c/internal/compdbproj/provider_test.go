package compdbproj

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"bmeditor-c/internal/provider"
)

func TestDetect_ARootDatabase(t *testing.T) {
	// Arrange
	with, without := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(with, "compile_commands.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	got, none := Provider{}.Detect(with), Provider{}.Detect(without)

	// Assert
	if got != 20 || none != 0 {
		t.Errorf("Detect = %d with a database, %d without; want 20 and 0", got, none)
	}
}

func TestCommands_AreTheDatabasesAsTheyAre(t *testing.T) {
	// Arrange
	root := t.TempDir()
	src := filepath.Join(root, "Engine", "Source")
	db := `[{"directory": "` + src + `", "file": "` + filepath.Join(src, "A.cpp") +
		`", "command": "clang++ @\"../Intermediate/A.cpp.o.rsp\" -c A.cpp"}]`
	if err := os.WriteFile(filepath.Join(root, "compile_commands.json"), []byte(db), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	ws, err := Provider{}.Load(context.Background(), root, provider.Options{})
	if err != nil {
		t.Fatal(err)
	}
	cmds, err := Provider{}.Commands(context.Background(), ws, provider.Options{})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 1 || cmds[0].Directory != src {
		t.Fatalf("commands = %+v", cmds)
	}
	want := []string{"clang++", "@../Intermediate/A.cpp.o.rsp", "-c", "A.cpp"}
	if got := cmds[0].Arguments; len(got) != len(want) || got[1] != want[1] {
		t.Errorf("arguments = %q, want %q", got, want)
	}
}
