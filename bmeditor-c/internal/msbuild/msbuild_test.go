package msbuild

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func fixture(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "vs-solution"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReadSolution_FoldersConfigurationsAndTheirMapping(t *testing.T) {
	// Act
	s, err := ReadSolution(filepath.Join(fixture(t), "Game.sln"))

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Configurations, []string{"Debug|x64", "Release|x64", "Debug|x86"}) {
		t.Fatalf("configurations %q", s.Configurations)
	}
	var names []string
	for _, e := range s.Top() {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"Libs", "Engine", "Game"}) {
		t.Fatalf("top %q", names)
	}
	if libs := s.Top()[0]; len(libs.Children) != 1 || libs.Children[0].Name != "Core" || len(libs.Files) != 1 {
		t.Fatalf("Libs %+v", libs)
	}
	game := s.Projects()[0]
	if game.Name != "Game" {
		t.Fatalf("first project %q: Visual Studio's startup default", game.Name)
	}
	if c := s.ProjectConfig(game, "Debug|x86"); c.Configuration != "Debug|Win32" || !c.Build {
		t.Fatalf("Debug|x86 builds Game as %+v", c)
	}
	engine := s.Projects()[2]
	if c := s.ProjectConfig(engine, "Release|x64"); c.Configuration != "Shipping|x64" || c.Build {
		t.Fatalf("Release|x64 has Engine as %+v", c)
	}
}

func TestLoadProject_ReadsItAsMSBuildWould(t *testing.T) {
	// Arrange
	root := fixture(t)

	// Act
	debug, err1 := LoadProject(filepath.Join(root, "Game", "Game.vcxproj"), Global{Configuration: "Debug|x64", SolutionPath: filepath.Join(root, "Game.sln")})
	release, err2 := LoadProject(filepath.Join(root, "Game", "Game.vcxproj"), Global{Configuration: "Release|x64", SolutionPath: filepath.Join(root, "Game.sln")})

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	sep := string(filepath.Separator)
	if got := debug.TargetPath(); got != filepath.Join(root, "x64", "Debug", "Game.exe") {
		t.Fatalf("debug target %s", got)
	}
	if got := release.TargetPath(); got != filepath.Join(root, "out", "Release", "Game.exe") {
		t.Fatalf("release target, OutDir from Directory.Build.props: %s", got)
	}
	if got := debug.Prop("LocalDebuggerWorkingDirectory"); got != filepath.Join(root, "Game")+sep+"data" {
		t.Fatalf("working folder from the .user file %q", got)
	}
	if !reflect.DeepEqual(debug.Configurations, []string{"Debug|Win32", "Debug|x64", "Release|x64"}) {
		t.Fatalf("configurations %q", debug.Configurations)
	}
	filters := map[string]string{}
	for _, it := range debug.Items {
		filters[filepath.Base(it.Path)] = it.Filter
	}
	if filters["legacy.c"] != `Source Files\Legacy` || filters["player.h"] != "Header Files" || filters["README.md"] != "" {
		t.Fatalf("filters %v", filters)
	}
	debugUnits, releaseUnits := debug.Units(false), release.Units(false)
	if len(debugUnits) != 3 || len(releaseUnits) != 2 {
		t.Fatalf("units: %d in Debug, %d in Release (legacy.c is excluded there)", len(debugUnits), len(releaseUnits))
	}
	player := debugUnits[1]
	if player.Standard != "c++20" || !reflect.DeepEqual(player.Defines, []string{"PLAYER", "GAME", "COMMON=1", "UNICODE", "_UNICODE", "_DEBUG"}) {
		t.Fatalf("player.cpp %+v", player)
	}
	if !reflect.DeepEqual(player.Includes, []string{filepath.Join(root, "Core", "include"), filepath.Join(root, "third_party")}) {
		t.Fatalf("includes %q", player.Includes)
	}
	if legacy := debugUnits[2]; legacy.Lang != model.C {
		t.Fatalf("legacy.c is %s", legacy.Lang)
	}
	if releaseUnits[0].Standard != "c++17" {
		t.Fatalf("release standard %q", releaseUnits[0].Standard)
	}
}

func TestLoadProject_WildcardsAndUnrealStyleNMake(t *testing.T) {
	// Arrange
	root := fixture(t)

	// Act
	core, err1 := LoadProject(filepath.Join(root, "Core", "Core.vcxproj"), Global{Configuration: "Debug|x64"})
	engine, err2 := LoadProject(filepath.Join(root, "Tools", "Engine.vcxproj"), Global{Configuration: "Development_Editor|x64"})

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if units := core.Units(false); len(units) != 2 || core.Type() != "StaticLibrary" || filepath.Base(core.TargetPath()) != "Core.lib" {
		t.Fatalf("core %d units, %s, %s", len(units), core.Type(), core.TargetPath())
	}
	u := engine.Units(false)[0]
	if !engine.NMake() || u.Standard != "c++20" || !reflect.DeepEqual(u.Defines, []string{"WITH_EDITOR=1", "UE_BUILD_DEVELOPMENT=1"}) {
		t.Fatalf("engine %+v", u)
	}
	if len(u.Includes) != 2 || len(u.Forced) != 1 || !strings.HasSuffix(u.Forced[0], "Definitions.h") {
		t.Fatalf("engine includes %q forced %q", u.Includes, u.Forced)
	}
	if got := engine.TargetPath(); got != filepath.Join(root, "Binaries", "Win64", "GameEditor.exe") {
		t.Fatalf("NMake output %s", got)
	}
}

func TestProvider_LoadsTheSolutionForTheExplorer(t *testing.T) {
	// Arrange
	root := fixture(t)
	o := provider.Options{Settings: settings.From(map[string]string{"configuration": "Debug", "platform": "x64"})}

	// Act
	ws, err := Provider{}.Load(t.Context(), root, o)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if ws.Active.Label() != "Debug|x64" || len(ws.Configurations) != 3 || ws.Startup != "Game" {
		t.Fatalf("active %s, %d configurations, startup %q", ws.Active.Label(), len(ws.Configurations), ws.Startup)
	}
	var game *model.Item
	for _, it := range ws.Solution.Items {
		if it.Name == "Game" {
			game = it
		}
	}
	if game == nil || game.Project == nil || !game.Project.Built || game.Project.References[0] != "Core" {
		t.Fatalf("Game %+v", game)
	}
	var top []string
	for _, c := range game.Children {
		top = append(top, c.Kind+":"+c.Name)
	}
	if !reflect.DeepEqual(top, []string{"filter:Header Files", "filter:Source Files", "file:README.md"}) {
		t.Fatalf("Game's children %q", top)
	}
	for _, tg := range ws.Targets {
		if tg.ID == "Game" && !reflect.DeepEqual(tg.Args, []string{"--level", "2", "Big World"}) {
			t.Fatalf("Game's arguments %q", tg.Args)
		}
	}
}

func TestProvider_CommandsMatchTheGoldenFile(t *testing.T) {
	// Arrange
	if runtime.GOOS == "windows" {
		t.Skip("the golden file is the GNU style")
	}
	root := fixture(t)
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})
	if err != nil {
		t.Fatal(err)
	}
	host := compdb.Host
	compdb.Host = func(l model.Lang) string { return map[bool]string{true: "clang", false: "clang++"}[l == model.C] }
	t.Cleanup(func() { compdb.Host = host })

	// Act
	cmds, err := Provider{}.Commands(t.Context(), ws, provider.Options{})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	for i := range cmds {
		rel := func(s string) string { return strings.ReplaceAll(s, root, "$ROOT") }
		cmds[i].Directory, cmds[i].File = rel(cmds[i].Directory), rel(cmds[i].File)
		for j := range cmds[i].Arguments {
			cmds[i].Arguments[j] = rel(cmds[i].Arguments[j])
		}
	}
	got, _ := json.MarshalIndent(cmds, "", "  ")
	golden := filepath.Join("testdata", "commands.golden.json")
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(golden, append(got, '\n'), 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if strings.TrimSpace(string(got)) != strings.TrimSpace(string(want)) {
		t.Fatalf("commands differ from %s:\n%s", golden, got)
	}
}

func TestProvider_BuildsWithMSBuildOnlyOnWindows(t *testing.T) {
	// Arrange
	root := fixture(t)
	ws, _ := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})

	// Act
	_, err := Provider{}.Build(ws, provider.Options{}, provider.VerbBuild, "")

	// Assert
	if runtime.GOOS != "windows" && err == nil {
		t.Fatal("MSBuild builds C++ only on Windows")
	}
}

func TestDetect(t *testing.T) {
	if (Provider{}).Detect(fixture(t)) != 40 || (Provider{}).Detect(t.TempDir()) != 0 {
		t.Fatal("detect")
	}
}

func TestSolutionTarget_NamesAProjectInAFolderByItsPath(t *testing.T) {
	// Arrange
	s, err := ReadSolution(filepath.Join(fixture(t), "Game.sln"))
	if err != nil {
		t.Fatal(err)
	}
	within := map[string]string{}
	for _, e := range s.Projects() {
		within[strings.ToLower(e.Name)] = s.Within(e)
	}

	// Act
	build := solutionTarget(within, "Core", "Build")
	rebuild := solutionTarget(within, "core", "Rebuild")
	top := solutionTarget(within, "Game", "Clean")
	unknown := solutionTarget(within, "My.App", "Build")

	// Assert
	if build != `Libs\Core` || rebuild != `Libs\Core:Rebuild` {
		t.Fatalf("Core builds as %q and rebuilds as %q, not in its folder Libs", build, rebuild)
	}
	if top != "Game:Clean" {
		t.Fatalf("Game, in no folder, cleans as %q", top)
	}
	if unknown != "My_App" {
		t.Fatalf("a name outside the solution builds as %q", unknown)
	}
}
