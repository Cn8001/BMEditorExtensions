package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestFrom_ReadsValuesOverTheDefaults(t *testing.T) {
	// Act
	s := From(map[string]string{"clangdArgs": "--log=error; -j=4", "clangTidy": "true", "inactiveRegions": "false", "configuration": " Release ", "compiler": "x86_64-elf-gcc"})

	// Assert
	if !reflect.DeepEqual(s.ClangdArgs, []string{"--log=error", "-j=4"}) || !s.ClangTidy || s.InactiveRegions {
		t.Fatalf("settings %+v", s)
	}
	if s.Configuration != "Release" || s.HeaderInsertion != "never" || s.Raw["compiler"] != "x86_64-elf-gcc" {
		t.Fatalf("settings %+v", s)
	}
}

func TestLoad_ReadsWhatSaveWroteElseTheProjectFile(t *testing.T) {
	// Arrange
	data, root := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(root, "game.bmproj"), []byte(`{"settings":{"c.configuration":"Debug","csharp.solution":"x"}}`), 0o644)

	// Act
	before := Load(data, root)
	saved := From(map[string]string{"configuration": "Release"})
	err := Save(data, root, saved)
	after := Load(data, root)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if before.Configuration != "Debug" || before.Raw["solution"] != "" {
		t.Fatalf("from the project file %+v", before)
	}
	if after.Configuration != "Release" {
		t.Fatalf("after save %+v", after)
	}
}

func TestFolder_IsOnePerWorkspaceAndOutsideIt(t *testing.T) {
	a, b := Folder("/data", "/w/game"), Folder("/data", "/w/tools")
	if a == b || filepath.Dir(filepath.Dir(a)) != "/data" {
		t.Fatalf("folders %s %s", a, b)
	}
}
