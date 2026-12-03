package cmake

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

// fixture is a copy of testdata/cmake-project, so a configure writes into
// a temporary folder and never into the repository.
func fixture(t *testing.T) string {
	t.Helper()
	src, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "cmake-project"))
	root := filepath.Join(t.TempDir(), "shapes")
	if err := os.CopyFS(root, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	return root
}

func needCMake(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("cmake"); err != nil {
		t.Skip("cmake is not installed")
	}
}

func TestPresets_InheritExpandAndSkip(t *testing.T) {
	// Arrange
	root := fixture(t)

	// Act
	presets := Presets(root)

	// Assert
	var names []string
	for _, p := range presets {
		names = append(names, p.Name)
	}
	want := []string{"debug", "release"}
	if runtime.GOOS == "windows" {
		want = append(want, "windows-only")
	}
	if !slices.Equal(names, want) {
		t.Fatalf("presets %q, want %q", names, want)
	}
	debug, release := presets[0], presets[1]
	if debug.BinaryDir != filepath.Join(root, "out", "debug") {
		t.Fatalf("binaryDir %q", debug.BinaryDir)
	}
	if debug.BuildType != "Debug" || release.BuildType != "Release" {
		t.Fatalf("build types %q %q", debug.BuildType, release.BuildType)
	}
	if debug.Cache["CMAKE_EXPORT_COMPILE_COMMANDS"] != "ON" {
		t.Fatalf("an inherited bool cache variable: %v", debug.Cache)
	}
}

func TestPresets_UserPresetsAndTheDefaultBinaryDir(t *testing.T) {
	// Arrange
	root := t.TempDir()
	user := `{"version":3,"configurePresets":[{"name":"mine","generator":"Ninja","cacheVariables":{"CMAKE_BUILD_TYPE":"RelWithDebInfo"}}]}`
	if err := os.WriteFile(filepath.Join(root, "CMakeUserPresets.json"), []byte(user), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	presets := Presets(root)

	// Assert
	if len(presets) != 1 || presets[0].Generator != "Ninja" || presets[0].BinaryDir != filepath.Join(root, "build", "mine") {
		t.Fatalf("presets %+v", presets)
	}
}

func TestLoad_UnconfiguredUntilCMakeReplies(t *testing.T) {
	// Arrange
	root := fixture(t)
	s := settings.Defaults()
	s.Preset = "release"

	// Act
	ws, err := Provider{}.Load(context.Background(), root, provider.Options{Settings: s})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if ws.State != "unconfigured" || ws.Active.Name != "release" || len(ws.Configurations) < 2 {
		t.Fatalf("workspace %s active %q configurations %v", ws.State, ws.Active.Name, ws.Configurations)
	}
	if len(ws.Solution.Items) != 1 || len(ws.Solution.Items[0].Children) == 0 {
		t.Fatalf("an unconfigured project still shows its files: %+v", ws.Solution.Items)
	}
	cmds, err := Provider{}.Commands(context.Background(), ws, provider.Options{Settings: s})
	if err != nil || len(cmds) != 0 {
		t.Fatalf("commands before a configure: %v %v", cmds, err)
	}
}

func TestBuild_ConfigureWithAPresetAndBuildVerbs(t *testing.T) {
	// Arrange
	needCMake(t)
	root := fixture(t)
	o := provider.Options{Settings: settings.Defaults()}
	ws, err := Provider{}.Load(context.Background(), root, o)
	if err != nil {
		t.Fatal(err)
	}
	build := filepath.Join(root, "out", "debug")

	// Act
	configure, err1 := Provider{}.Build(ws, o, provider.VerbConfigure, "")
	rebuild, err2 := Provider{}.Build(ws, o, provider.VerbRebuild, "viewer")
	clean, err3 := Provider{}.Build(ws, o, provider.VerbClean, "")

	// Assert
	for _, err := range []error{err1, err2, err3} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(configure.Args, " "); got != "--preset debug -DCMAKE_EXPORT_COMPILE_COMMANDS=ON" {
		t.Fatalf("configure %q", got)
	}
	if _, err := os.Stat(filepath.Join(build, ".cmake", "api", "v1", "query", client, "query.json")); err != nil {
		t.Fatalf("configure writes the File API query first: %v", err)
	}
	if got := strings.Join(rebuild.Args, " "); got != "--build "+build+" --config Debug --clean-first --target viewer" {
		t.Fatalf("rebuild %q", got)
	}
	if got := strings.Join(clean.Args, " "); got != "--build "+build+" --config Debug --target clean" {
		t.Fatalf("clean %q", got)
	}
	if configure.Parser != "cmake" || configure.Dir != root {
		t.Fatalf("exec %+v", configure)
	}
}

func TestBuild_ABuildTypeWithoutPresets(t *testing.T) {
	// Arrange
	needCMake(t)
	root := fixture(t)
	os.Remove(filepath.Join(root, "CMakePresets.json"))
	s := settings.Defaults()
	s.Configuration = "RelWithDebInfo"
	o := provider.Options{Settings: s}
	ws, err := Provider{}.Load(context.Background(), root, o)
	if err != nil {
		t.Fatal(err)
	}

	// Act
	configure, err := Provider{}.Build(ws, o, provider.VerbConfigure, "")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	build := filepath.Join(root, "build", "RelWithDebInfo")
	got := strings.Join(configure.Args, " ")
	if !strings.HasPrefix(got, "-S "+root+" -B "+build+" -DCMAKE_BUILD_TYPE=RelWithDebInfo -DCMAKE_EXPORT_COMPILE_COMMANDS=ON") {
		t.Fatalf("configure %q", got)
	}
	if Provider.Detect(Provider{}, root) != 30 {
		t.Fatal("a CMakeLists.txt alone scores 30")
	}
}

// TestProvider_ConfiguresARealProject runs CMake on the fixture: targets,
// the tree and the compilation database come from its reply.
func TestProvider_ConfiguresARealProject(t *testing.T) {
	// Arrange
	needCMake(t)
	root := fixture(t)
	o := provider.Options{Settings: settings.Defaults()}
	ws, err := Provider{}.Load(context.Background(), root, o)
	if err != nil {
		t.Fatal(err)
	}
	run(t, ws, o, provider.VerbConfigure)

	// Act
	ws, err = Provider{}.Load(context.Background(), root, o)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if ws.State != "ready" || ws.Name != "Shapes" {
		t.Fatalf("workspace %q %q", ws.State, ws.Name)
	}
	var targets []string
	for _, target := range ws.Targets {
		targets = append(targets, target.Name+map[bool]string{true: "*"}[target.Runnable])
	}
	slices.Sort(targets)
	if !slices.Equal(targets, []string{"shapes", "viewer*"}) {
		t.Fatalf("targets %q", targets)
	}
	if ws.Startup != "viewer" {
		t.Fatalf("startup %q", ws.Startup)
	}
	var lib *model.Item
	for _, item := range ws.Solution.Items {
		if item.Name == "shapes" {
			lib = item
		}
	}
	if lib == nil || lib.Project.Type != "StaticLibrary" || !hasFile(lib.Children, "shape.h") {
		t.Fatalf("the library's project %+v", lib)
	}

	cmds, err := Provider{}.Commands(context.Background(), ws, o)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, c := range cmds {
		files[filepath.Base(c.File)] = true
	}
	for _, f := range []string{"main.cpp", "shape.cpp", "area.c"} {
		if !files[f] {
			t.Fatalf("no command for %s in %v", f, files)
		}
	}

	run(t, ws, o, provider.VerbBuild)
	if _, err := os.Stat(ws.Targets[slices.IndexFunc(ws.Targets, func(t model.Target) bool { return t.Runnable })].Artifact); err != nil {
		t.Fatalf("the built program: %v", err)
	}
}

// TestCommands_FromTheCodeModel is the database without CMake's export: the
// compile groups say it.
func TestCommands_FromTheCodeModel(t *testing.T) {
	// Arrange
	needCMake(t)
	root := fixture(t)
	o := provider.Options{Settings: settings.Defaults()}
	ws, err := Provider{}.Load(context.Background(), root, o)
	if err != nil {
		t.Fatal(err)
	}
	run(t, ws, o, provider.VerbConfigure)
	if ws, err = (Provider{}).Load(context.Background(), root, o); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(root, "out", "debug", "compile_commands.json"))

	// Act
	cmds, err := Provider{}.Commands(context.Background(), ws, o)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	var main *model.Command
	for i := range cmds {
		if filepath.Base(cmds[i].File) == "main.cpp" {
			main = &cmds[i]
		}
	}
	if main == nil {
		t.Fatalf("no command for main.cpp in %+v", cmds)
	}
	args := strings.Join(main.Arguments, " ")
	for _, want := range []string{"-DSHAPES_VERSION=2", "-I" + filepath.Join(root, "lib", "include"), "-c " + main.File} {
		if !strings.Contains(args, want) {
			t.Fatalf("main.cpp's command %q lacks %q", args, want)
		}
	}
}

func run(t *testing.T, ws *model.Workspace, o provider.Options, verb string) {
	t.Helper()
	e, err := Provider{}.Build(ws, o, verb, "")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(e.Program, e.Args...)
	cmd.Dir = e.Dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v\n%s", verb, err, out)
	}
}

func hasFile(items []*model.Item, name string) bool {
	for _, item := range items {
		if item.Name == name || hasFile(item.Children, name) {
			return true
		}
	}
	return false
}
