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

func TestFrom_LLDBAndStatusBarSettings(t *testing.T) {
	// Act
	def := From(nil)
	set := From(map[string]string{"clangdStatus": "none", "lldbSymbols": "all", "lldbModuleBreakpoints": "false", "lldbUnknownModule": "skip", "lldbModules": "A-{module}.dll; B.dll"})

	// Assert
	if def.ClangdStatus != "all" || def.LLDBSymbols != "auto" || !def.LLDBModuleBreakpoints || def.LLDBUnknownModule != "search" || len(def.LLDBModules) != 0 {
		t.Errorf("defaults %+v", def)
	}
	if set.ClangdStatus != "none" || set.LLDBSymbols != "all" || set.LLDBModuleBreakpoints || set.LLDBUnknownModule != "skip" || len(set.LLDBModules) != 2 {
		t.Errorf("set %+v", set)
	}
}

func TestFind_TheNearestWorkspaceAbove(t *testing.T) {
	// Arrange
	data, root := t.TempDir(), t.TempDir()
	s := Defaults()
	s.LLDBSymbols = "all"
	if err := Save(data, root, s); err != nil {
		t.Fatal(err)
	}

	// Act
	got, found := Find(data, "", filepath.Join(root, "Source", "Game"))
	none, def := Find(data, filepath.Dir(root))

	// Assert
	if got != root || found.LLDBSymbols != "all" || none != "" || def.LLDBSymbols != "auto" {
		t.Errorf("found %q %q, and %q %q", got, found.LLDBSymbols, none, def.LLDBSymbols)
	}
}
