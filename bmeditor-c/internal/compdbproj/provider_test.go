package compdbproj

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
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

func TestLoad_TheProgramSettingIsTheStartup(t *testing.T) {
	// Arrange
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "compile_commands.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := provider.Options{Settings: settings.From(map[string]string{"program": "Engine/Binaries/Linux/UnrealEditor"})}

	// Act
	ws, err := Provider{}.Load(context.Background(), root, o)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(root, "Engine", "Binaries", "Linux", "UnrealEditor")
	if len(ws.Targets) != 1 || !ws.Targets[0].Runnable || ws.Targets[0].Artifact != want || ws.Startup != "UnrealEditor" {
		t.Errorf("targets = %+v, startup %q", ws.Targets, ws.Startup)
	}
}

func TestLoad_NoProgramNoTarget(t *testing.T) {
	// Arrange
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "compile_commands.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	ws, err := Provider{}.Load(context.Background(), root, provider.Options{})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Targets) != 0 || ws.Startup != "" {
		t.Errorf("targets = %+v, startup %q", ws.Targets, ws.Startup)
	}
}

func TestBuild_RunsTheBuildCommandFromTheFolder(t *testing.T) {
	// Arrange
	root := t.TempDir()
	ws := &model.Workspace{System: "compdb", Root: root}
	o := provider.Options{Settings: settings.From(map[string]string{"buildCommand": "Engine/Build/BatchFiles/Linux/Build.sh UnrealEditor Linux Development"})}

	// Act
	e, err := Provider{}.Build(ws, o, provider.VerbBuild, "UnrealEditor")
	_, unset := Provider{}.Build(ws, provider.Options{}, provider.VerbBuild, "")
	_, clean := Provider{}.Build(ws, o, provider.VerbClean, "")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if e.Program != filepath.Join(root, "Engine", "Build", "BatchFiles", "Linux", "Build.sh") || e.Dir != root || len(e.Args) != 3 || e.Args[0] != "UnrealEditor" {
		t.Errorf("exec = %+v", e)
	}
	if !errors.Is(unset, provider.ErrUnsupported) || !errors.Is(clean, provider.ErrUnsupported) {
		t.Errorf("without a command: %v; clean: %v; want ErrUnsupported", unset, clean)
	}
}

func TestLoad_TheProgramsArguments(t *testing.T) {
	// Arrange
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "compile_commands.json"), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	o := provider.Options{Settings: settings.From(map[string]string{"program": "bin/editor", "programArgs": `"/home/me/My Game/Game.uproject" -log`})}

	// Act
	ws, err := Provider{}.Load(context.Background(), root, o)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"/home/me/My Game/Game.uproject", "-log"}; len(ws.Targets) != 1 || !slices.Equal(ws.Targets[0].Args, want) {
		t.Fatalf("targets %+v, want the arguments %q", ws.Targets, want)
	}
}
