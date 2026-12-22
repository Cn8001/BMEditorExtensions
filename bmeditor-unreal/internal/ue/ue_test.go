package ue

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// game is a C++ project in a folder with a space, and its engine.
func game(t *testing.T) *Project {
	t.Helper()
	top := t.TempDir()
	engine, dir := filepath.Join(top, "UE_5.8"), filepath.Join(top, "My Games [new]", "Arena")
	put(t, filepath.Join(engine, "Engine", "Build", "BatchFiles", "RunUAT.sh"), "")
	put(t, filepath.Join(engine, "Engine", "Build", "Build.version"), `{"MajorVersion":5,"MinorVersion":8,"PatchVersion":4}`)
	put(t, filepath.Join(dir, "Arena.uproject"), "\ufeff"+`{"FileVersion":3,"EngineAssociation":"5.8"}`)
	put(t, filepath.Join(dir, "Source", "Shooter.Target.cs"), "Type = TargetType.Game;")
	put(t, filepath.Join(dir, "Source", "ShooterEditor.Target.cs"), "Type = TargetType.Editor;")
	put(t, filepath.Join(dir, "Source", "Arena", "Arena.Build.cs"), "")
	put(t, filepath.Join(dir, "Plugins", "Net", "Source", "Net", "Net.Build.cs"), "")
	put(t, filepath.Join(dir, "Plugins", "Net", "Intermediate", "Old.Build.cs"), "")
	p, err := Open(dir, filepath.Join(engine, "Engine"))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestOpen_ReadsTheProjectAndItsEngine(t *testing.T) {
	p := game(t)

	if p.Name != "Arena" || p.Version != "5.8.4" || p.Installed || p.Association != "5.8" {
		t.Errorf("project %+v", p)
	}
	if p.Target("Editor") != "ShooterEditor" || p.Target("Game") != "Shooter" {
		t.Errorf("targets %+v", p.Targets)
	}
	if len(p.Modules) != 2 || p.Modules[0].Name != "Arena" || p.Modules[1].Name != "Net" {
		t.Errorf("modules %+v", p.Modules)
	}
	if none, err := Open(t.TempDir(), ""); none != nil || err != nil {
		t.Errorf("a folder without a .uproject: %v, %v", none, err)
	}
}

func TestEngine_WhereEpicKeepsThem(t *testing.T) {
	top := t.TempDir()
	ini := put(t, filepath.Join(top, "Install.ini"), "[Other]\n{A}=/no\n\n[Installations]\r\n{B}=/other\r\n{a} = /src/UE\r\n")
	dat := put(t, filepath.Join(top, "LauncherInstalled.dat"), `{"InstallationList":[{"InstallLocation":"C:\\Epic\\UE_5.8","AppName":"UE_5.8"},{"InstallLocation":"x","AppName":"Fortnite"}]}`)

	if got := installations(ini, "{A}"); !slices.Equal(got, []string{"/src/UE"}) {
		t.Errorf("Install.ini: %q", got)
	}
	if got := launcher(dat, "5.8"); !slices.Equal(got, []string{`C:\Epic\UE_5.8`}) {
		t.Errorf("the launcher: %q", got)
	}
	put(t, filepath.Join(top, "Engine", "Build", "BatchFiles", "RunUAT.sh"), "")
	if got := findEngine("", filepath.Join(top, "Games", "Mine")); got != top {
		t.Errorf("a project in its engine: %q", got)
	}
}

func TestPackage_TheEditorsOwnSteps(t *testing.T) {
	p := game(t)

	c := p.pack("windows", PackageOptions{Configuration: "Shipping", Maps: "Main, Arena", Pak: true, SkipEditor: true, Extra: `-ubtargs="-a -b"`})
	unix := p.pack("linux", PackageOptions{Output: t.TempDir()})

	if filepath.Base(c.Program) != "RunUAT.bat" || filepath.Base(unix.Program) != "RunUAT.sh" {
		t.Errorf("programs %s, %s", c.Program, unix.Program)
	}
	for _, want := range []string{"BuildCookRun", "-project=" + p.File, "-platform=Win64", "-clientconfig=Shipping", "-map=Main+Arena", "-iostore", "-nocompileeditor", "-ubtargs=-a -b",
		"-archivedirectory=" + filepath.Join(p.Dir, "Saved", "Packaged")} {
		if !slices.Contains(c.Args, want) {
			t.Errorf("no %s in %q", want, c.Args)
		}
	}
	for _, not := range []string{"-pak", "-clean", "-distribution", "-nocompileeditor"} {
		if slices.Contains(unix.Args, not) {
			t.Errorf("%s in %q", not, unix.Args)
		}
	}
	if !slices.Contains(unix.Args, "-platform=Linux") || !slices.Contains(unix.Args, "-clientconfig=Development") {
		t.Errorf("the defaults: %q", unix.Args)
	}
}

func TestSetup_WritesTheCExtensionsSettingsAndKeepsTheRest(t *testing.T) {
	// Arrange
	p := game(t)
	file := put(t, filepath.Join(p.Dir, "Arena.bmproj"), `{"name":"Arena","kind":"empty","settings":{"c.formatOnSave":"true"},"run":{"args":"-x"}}`)
	untouched := p.Untouched()
	_, early := p.Setup()
	put(t, p.Generated(), "")

	// Act
	changed, err := p.Setup()
	again, _ := p.Setup()

	// Assert
	if early == nil || !untouched || p.Untouched() {
		t.Errorf("before the project files: %v; untouched before %v, after %v", early, untouched, p.Untouched())
	}
	if err != nil || len(changed) != len(p.CSettings()) || len(again) != 0 {
		t.Fatalf("changed %q, then %q, %v", changed, again, err)
	}
	_, f, _ := readFile(p.Dir)
	if f.Kind != "cpp" || f.Settings["c.formatOnSave"] != "true" {
		t.Errorf("file %+v", f)
	}
	for k, v := range p.CSettings() {
		if f.Settings[k] != v {
			t.Errorf("%s = %q, want %q", k, f.Settings[k], v)
		}
	}
	if raw, _ := os.ReadFile(file); !strings.Contains(string(raw), `"args": "-x"`) {
		t.Errorf("the run options went: %s", raw)
	}
}

func TestSettings_OnEachSystem(t *testing.T) {
	p := game(t)

	win, linux := p.cSettings("windows"), p.cSettings("linux")

	if win["c.solution"] != "Arena.sln" || win["c.configuration"] != "Development Editor" || win["c.platform"] != "Win64" || win["c.startupProject"] != "Arena" {
		t.Errorf("windows %q", win)
	}
	build := filepath.Join(p.Engine, "Engine/Build/BatchFiles/Linux/Build.sh")
	if want := build + ` ShooterEditor Linux Development "-Project=` + p.File + `" -WaitMutex`; linux["c.buildCommand"] != want {
		t.Errorf("build %q, want %q", linux["c.buildCommand"], want)
	}
	if linux["c.programArgs"] != `"`+p.File+`"` || filepath.Base(linux["c.program"]) != "UnrealEditor" {
		t.Errorf("linux %q", linux)
	}
}

func TestSetup_ABlueprintProjectHasNothingToSetUp(t *testing.T) {
	p := game(t)
	p.Targets = nil

	if _, err := p.Setup(); !errors.Is(err, ErrNoCode) {
		t.Errorf("err %v", err)
	}
}

func TestNewClass_FromTheEnginesTemplates(t *testing.T) {
	// Arrange
	p := game(t)
	templates := filepath.Join(p.Engine, "Engine", "Content", "Editor", "Templates")
	put(t, filepath.Join(templates, "ActorClass.h.template"), "%COPYRIGHT_LINE%\r\n\r\n#pragma once\r\n%BASE_CLASS_INCLUDE_DIRECTIVE%\r\n#include \"%UNPREFIXED_CLASS_NAME%.generated.h\"\r\n\r\nUCLASS(%UCLASS_SPECIFIER_LIST%)\r\nclass %CLASS_MODULE_API_MACRO%%PREFIXED_CLASS_NAME% : public %PREFIXED_BASE_CLASS_NAME%\r\n{\r\n\t%CLASS_PROPERTIES%\r\n};\r\n")
	put(t, filepath.Join(templates, "ActorClass.cpp.template"), "%PCH_INCLUDE_DIRECTIVE%\n%MY_HEADER_INCLUDE_DIRECTIVE%\n")
	put(t, filepath.Join(p.Dir, "Config", "DefaultGame.ini"), "[/Script/EngineSettings.GeneralProjectSettings]\nCopyrightNotice=Mine 2026\n")
	net := p.Modules[1].Dir
	put(t, filepath.Join(net, "Public", "Net.h"), "")
	put(t, filepath.Join(net, "Private", "Net.cpp"), "")

	// Act
	header, _, err := p.NewClass("actor", "Enemy", "Arena", "")
	_, split, err2 := p.NewClass("actor", "Peer", "Net", `Peers\Wire`)
	_, _, twice := p.NewClass("actor", "Enemy", "Arena", "")
	_, _, outside := p.NewClass("actor", "Other", "Arena", "../..")
	_, _, bad := p.NewClass("actor", "2Fast", "Arena", "")

	// Assert
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	raw, _ := os.ReadFile(header)
	want := "// Mine 2026\n\n#pragma once\n#include \"GameFramework/Actor.h\"\n#include \"Enemy.generated.h\"\n\nUCLASS()\nclass ARENA_API AEnemy : public AActor\n{\n};\n"
	if string(raw) != want {
		t.Errorf("header\n%s\nwant\n%s", raw, want)
	}
	raw, _ = os.ReadFile(split)
	if split != filepath.Join(net, "Private", "Peers", "Wire", "Peer.cpp") || string(raw) != "#include \"Peers/Wire/Peer.h\"\n" || !exists(filepath.Join(net, "Public", "Peers", "Wire", "Peer.h")) {
		t.Errorf("%s: %s", split, raw)
	}
	if twice == nil || outside == nil || bad == nil {
		t.Errorf("twice %v, outside %v, bad name %v", twice, outside, bad)
	}
}

func TestPick_TheProgramsOfUnreal(t *testing.T) {
	p := game(t)
	pre := "/pkg/Arena/Binaries/" + Platform() + "/"

	got := p.pick([]Process{
		{PID: 1, Path: `C:\UE\Engine\Binaries\Win64\UnrealEditor.exe`, Args: `UnrealEditor.exe C:\Other\Other.uproject`},
		{PID: 2, Path: "/ue/Engine/Binaries/Linux/UnrealEditor", Args: "UnrealEditor /g/arena.uproject"},
		{PID: 3, Path: "/ue/Engine/Binaries/Linux/ShaderCompileWorker", Args: "Arena.uproject"},
		{PID: 4, Path: "/pkg/Shooter"}, // only starts the next
		{PID: 5, Path: pre + "Shooter"},
		{PID: 6, Path: pre + "Shooter-" + Platform() + "-Shipping"},
		{PID: 7, Path: "/ue/Engine/Binaries/Linux/UnrealEditor-Linux-DebugGame", Args: "x /g/Arena.uproject"},
	})

	var pids []int
	for _, x := range got {
		pids = append(pids, x.PID)
	}
	if !slices.Equal(pids, []int{7, 6, 5, 2, 1}) || !got[3].Ours || got[4].Ours || got[4].Name != "UnrealEditor" {
		t.Errorf("picked %+v", got)
	}
}

func TestAttach_TheCExtensionsDebuggers(t *testing.T) {
	p := game(t)

	lldb, gdb := p.Attach(7, "/ue/UnrealEditor", "lldb"), p.Attach(7, "/ue/UnrealEditor", "gdb")

	if lldb.Adapter != "c/lldb" || lldb.Request != "attach" || lldb.Args["pid"] != 7 || lldb.Args["bmeditorWorkspace"] != p.Dir || lldb.Title != "UnrealEditor" {
		t.Errorf("lldb %+v", lldb)
	}
	if _, ours := gdb.Args["bmeditorWorkspace"]; gdb.Adapter != "c/gdb" || ours {
		t.Errorf("gdb %+v", gdb)
	}
}

func TestLog_FollowsAcrossARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Arena.log")
	l := &Log{Path: path}
	_, _, missing := l.Poll()
	put(t, path, "\ufeffLog file open\r\nLogTemp: ha")
	first, fresh, _ := l.Poll()
	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	_, _ = f.WriteString("lf\r\n")
	f.Close()
	second, still, _ := l.Poll()
	_ = os.Rename(path, path+"-backup")
	put(t, path, "a new one, longer than the last was before\n")
	third, again, _ := l.Poll()

	if missing == nil || !fresh || still || !again {
		t.Errorf("missing %v, fresh %v %v %v", missing, fresh, still, again)
	}
	if !slices.Equal(first, []string{"Log file open"}) || !slices.Equal(second, []string{"LogTemp: half"}) || len(third) != 1 {
		t.Errorf("lines %q %q %q", first, second, third)
	}
}

func TestParseProblem(t *testing.T) {
	for line, want := range map[string]Problem{
		`C:\Game\A.cpp(12): error C2065: 'x': undeclared identifier`: {Line: 12, Col: 1, Severity: "error", Message: "C2065: 'x': undeclared identifier"},
		`/Game/A.h(7): Error: Unrecognized type 'FFoo'`:              {Line: 7, Col: 1, Severity: "error", Message: "Unrecognized type 'FFoo'"},
		`/Game/A.cpp:3:9: warning: unused variable 'x'`:              {Line: 3, Col: 9, Severity: "warning", Message: "unused variable 'x'"},
	} {
		got, ok := ParseProblem(line)
		if !ok || got.Line != want.Line || got.Col != want.Col || got.Severity != want.Severity || got.Message != want.Message {
			t.Errorf("%s: %+v, %v", line, got, ok)
		}
	}
	for _, line := range []string{"LogCook: Display: Cooked packages 12", "[2/9] Compile A.cpp", "BUILD SUCCESSFUL"} {
		if got, ok := ParseProblem(line); ok {
			t.Errorf("%s: %+v", line, got)
		}
	}
}

func TestPlugin_OnItsOwnGetsAHost(t *testing.T) {
	// Arrange
	dir := filepath.Join(t.TempDir(), "My Plugin")
	engine := game(t).Engine
	put(t, filepath.Join(dir, "Net.uplugin"), `{"EngineVersion":"5.9.0","Modules":[{"Name":"Net","Type":"Runtime"},{"Name":"NetServer","Type":"ServerOnly"}],"Plugins":[{"Name":"Niagara","Enabled":true}]}`)
	put(t, filepath.Join(dir, "Source", "Net", "Net.Build.cs"), "")
	put(t, filepath.Join(dir, "My.bmproj"), `{"name":"My","kind":"cpp"}`)

	// Act
	p, err := Open(dir, engine)
	if err != nil {
		t.Fatal(err)
	}
	untouched := p.Untouched()
	err = p.writeHost("windows", hostName)

	// Assert
	if err != nil || p.Name != "Net" || p.Ready() != nil || !untouched || len(p.Modules) != 1 || File(dir) != p.File {
		t.Errorf("plugin %+v, untouched %v, %v", p, untouched, err)
	}
	host, _ := os.ReadFile(p.File)
	target, _ := os.ReadFile(filepath.Join(filepath.Dir(p.File), "Source", "HostEditor.Target.cs"))
	if !strings.Contains(string(host), `"Niagara"`) || !strings.Contains(string(target), `{ "Net" }`) {
		t.Errorf("host %s\ntarget %s", host, target)
	}
	if c := p.generate("linux"); slices.Contains(c.Args, "-project="+p.File) || !slices.Contains(c.Args, "IndexEditor") {
		t.Errorf("generate %q", c.Args)
	}
	if s := p.cSettings("windows"); s["c.system"] != "compdb" || s["c.buildCommand"] != "Intermediate/Host/Build.bat" || s["c.solution"] != "" {
		t.Errorf("settings %q", s)
	}
	if !exists(filepath.Join(filepath.Dir(p.File), "Build.bat")) || filepath.Base(p.generated("windows")) != "compile_commands.json" {
		t.Error("no Build.bat, or a solution is waited for")
	}
}

func TestPluginEngine_TheProjectsItIsInElseTheNewest(t *testing.T) {
	top := t.TempDir()
	for v, minor := range map[string]string{"old": "7", "new": "8"} {
		put(t, filepath.Join(top, v, "Engine", "Build", "BatchFiles", "RunUAT.sh"), "")
		put(t, filepath.Join(top, v, "Engine", "Build", "Build.version"), `{"MajorVersion":5,"MinorVersion":`+minor+`}`)
	}
	put(t, filepath.Join(top, "old", "Game", "Game.uproject"), "{}")

	if got := newest([]string{filepath.Join(top, "gone"), filepath.Join(top, "old"), filepath.Join(top, "new")}); got != filepath.Join(top, "new") {
		t.Errorf("newest %s", got)
	}
	if got := pluginEngine(filepath.Join(top, "old", "Game", "Plugins", "Net"), "5.9"); got != filepath.Join(top, "old") {
		t.Errorf("in a project: %s", got)
	}
}
