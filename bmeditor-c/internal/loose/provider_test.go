package loose

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		os.MkdirAll(filepath.Dir(path), 0o755)
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCommands_ACOnlyFolderHasItsHeadersReadAsC(t *testing.T) {
	// Arrange
	root := t.TempDir()
	write(t, root, map[string]string{"main.c": "int main(void){return 0;}\n", "include/list.h": "struct list;\n"})
	o := provider.Options{Settings: settings.From(map[string]string{"includeDirs": "include", "freestanding": "true"})}
	ws, err := Provider{}.Load(t.Context(), root, o)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	cmds, _ := Provider{}.Commands(t.Context(), ws, o)

	// Assert
	if len(cmds) != 2 {
		t.Fatalf("commands %+v", cmds)
	}
	if !slices.Equal(cmds[0].Arguments[:3], []string{"gcc", "-x", "c"}) || !slices.Contains(cmds[0].Arguments, "-I"+filepath.Join(root, "include")) {
		t.Fatalf("main.c %q", cmds[0].Arguments)
	}
	if cmds[1].Arguments[2] != "c-header" {
		t.Fatalf("list.h %q", cmds[1].Arguments)
	}
}

func TestBuild_CAndCppTogetherWithTheCppCompiler(t *testing.T) {
	// Arrange
	root := t.TempDir()
	write(t, root, map[string]string{
		"util.c":   "int twice(int x) { return 2 * x; }\n",
		"main.cpp": "extern \"C\" int twice(int);\nint main() { return twice(21) == 42 ? 0 : 1; }\n",
	})
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	ex, err := Provider{}.Build(ws, provider.Options{}, provider.VerbBuild, "")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if ex.Program != "g++" || !slices.Contains(ex.Args, "-x") {
		t.Fatalf("exec %+v", ex)
	}
	if _, err := exec.LookPath("g++"); err != nil {
		t.Skip("g++ is not installed")
	}
	if out, err := exec.Command(ex.Program, ex.Args...).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if err := exec.Command(ws.Targets[0].Artifact).Run(); err != nil {
		t.Fatalf("the program failed: %v", err)
	}
}

func TestCppCompiler(t *testing.T) {
	cases := map[string]string{"gcc": "g++", "clang": "clang++", "cc": "c++", "/opt/x/bin/arm-none-eabi-gcc": "/opt/x/bin/arm-none-eabi-g++", "gcc.exe": "g++.exe", "icx": "icx"}
	for in, want := range cases {
		if got := CppCompiler(in); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestDetect_WeakerThanABuildSystem(t *testing.T) {
	root := t.TempDir()
	if (Provider{}).Detect(root) != 0 {
		t.Fatal("an empty folder")
	}
	write(t, root, map[string]string{"a.cpp": ""})
	if (Provider{}).Detect(root) != 10 {
		t.Fatal("a folder of sources")
	}
}

func TestLoad_AnOutputOutsideTheFolderIsRefused(t *testing.T) {
	// Arrange
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.c"), []byte("int main(void){return 0;}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := settings.Defaults()
	s.Raw["output"] = "../elsewhere/app"

	// Act
	_, err := Provider{}.Load(context.Background(), root, provider.Options{Settings: s})

	// Assert
	if err == nil || !strings.Contains(err.Error(), "inside the project") {
		t.Fatalf("err %v", err)
	}
}

// A C++ source gets no C include folders: clangd asks the compiler for
// C++'s, in their order (<cstdlib> includes the next <stdlib.h>).
func TestCommands_LeaveTheCompilersFoldersToClangd(t *testing.T) {
	// Arrange
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "main.cpp"), []byte("int main() {}\n"), 0o644)
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	cmds, err := Provider{}.Commands(t.Context(), ws, provider.Options{})

	// Assert
	if err != nil || len(cmds) != 1 {
		t.Fatalf("%v %v", cmds, err)
	}
	if slices.Contains(cmds[0].Arguments, "-isystem") {
		t.Fatalf("system folders given by hand: %q", cmds[0].Arguments)
	}
}
