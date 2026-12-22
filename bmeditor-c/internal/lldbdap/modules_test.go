package lldbdap

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

// write makes files (by slash path, in dir) and answers dir.
func write(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestModuleOf_TheNearestBuildFileAbove(t *testing.T) {
	// Arrange
	dir := write(t, t.TempDir(), map[string]string{
		"Source/Game/Game.Build.cs":                  "",
		"Source/Game/Private/AI/Brain.cpp":           "",
		"Source/Game/Nested/Nested.build.cs":         "",
		"Source/Game/Nested/Private/Nested.cpp":      "",
		"Source/Game.Target.cs":                      "",
		"Plugins/Fly/Source/Fly/Fly.Build.cs":        "",
		"Plugins/Fly/Intermediate/Source/X.Build.cs": "",
		"Game.uproject":                              "",
	})
	at := func(p string) []string { return moduleOf(filepath.Join(dir, filepath.FromSlash(p))) }

	// Act and assert
	if got := at("Source/Game/Private/AI/Brain.cpp"); !reflect.DeepEqual(got, []string{"Game"}) {
		t.Errorf("Brain.cpp is in %v", got)
	}
	if got := at("Source/Game/Nested/Private/Nested.cpp"); !reflect.DeepEqual(got, []string{"Nested"}) {
		t.Errorf("Nested.cpp is in %v", got)
	}
	if got := at("Source/Loose.cpp"); got != nil {
		t.Errorf("Loose.cpp is in %v", got)
	}
	if got := projectModules(dir); !reflect.DeepEqual(got, []string{"Game", "Nested", "Fly"}) {
		t.Errorf("the project's modules %v", got)
	}
	if !unreal(filepath.Join(dir, "Source", "Game")) || unreal(filepath.Dir(dir)) {
		t.Error("whether a folder is in an Unreal project")
	}
}

func TestLibraries_NamesPerTargetAndConfiguration(t *testing.T) {
	for _, c := range []struct{ goos, program, want string }{
		{"windows", "", "UnrealEditor-RenderCore.dll"},
		{"windows", "UnrealEditor.exe", "UnrealEditor-RenderCore-Win64-DebugGame.dll"},
		{"windows", "MyEditor-Win64-DebugGame.exe", "MyEditor-RenderCore.dll"},
		{"windows", "MyEditor-Cmd.exe", "MyEditor-RenderCore.dll"},
		{"linux", "UnrealEditor", "libUnrealEditor-RenderCore.so"},
		{"darwin", "", "UnrealEditor-RenderCore.dylib"},
	} {
		if got := libraries(c.goos, "RenderCore", c.program); !slices.Contains(got, c.want) {
			t.Errorf("%s %s: %v has no %s", c.goos, c.program, got, c.want)
		}
	}
	if got := shlibs([]string{"A", "B"}, "Game.exe", []string{"X-{module}.dll", "Y.dll"}); !slices.Contains(got, "X-B.dll") || !slices.Contains(got, "Y.dll") || !slices.Contains(got, "Game.exe") {
		t.Errorf("shlibs %v", got)
	}
}
