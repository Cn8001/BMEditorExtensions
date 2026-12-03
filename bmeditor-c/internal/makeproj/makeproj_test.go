package makeproj

import (
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

func TestParse_CompilerCallsWithTheirFolders(t *testing.T) {
	// Arrange
	out := strings.Join([]string{
		"make: Entering directory '/w'",
		"mkdir -p build",
		`gcc -std=c11 -Iinclude -DNAME=\"x\" -c src/main.c -o build/main.o`,
		`ccache g++ -std=c++20 \`,
		`  -c src/app.cpp -o build/app.o`,
		"make[1]: Entering directory '/w/lib'",
		"cd sub && CFLAGS=-O2 arm-none-eabi-gcc -c ../greet.c -o greet.o",
		"ar rcs libgreet.a greet.o",
		"make[1]: Leaving directory '/w/lib'",
		"gcc -o build/demo build/main.o build/app.o lib/libgreet.a",
		"gcc -shared -o build/libx.so build/main.o",
		"echo gcc -c not/a/call.c",
		"make: Leaving directory '/w'",
	}, "\n")

	// Act
	run := Parse(out, "/w")

	// Assert
	var got []string
	for _, c := range run.Commands {
		got = append(got, c.Directory+" "+c.File+" "+c.Arguments[0])
	}
	want := []string{"/w /w/src/main.c gcc", "/w /w/src/app.cpp g++", "/w/lib/sub /w/lib/greet.c arm-none-eabi-gcc"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands\n got %q\nwant %q", got, want)
	}
	if run.Commands[0].Arguments[3] != `-DNAME="x"` {
		t.Fatalf("quotes %q", run.Commands[0].Arguments)
	}
	if !reflect.DeepEqual(run.Programs, []string{"/w/build/demo"}) {
		t.Fatalf("programs %q", run.Programs)
	}
}

func TestProvider_ReadsARealMakefile(t *testing.T) {
	// Arrange
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not installed")
	}
	root, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "make-project"))

	// Act
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	cmds, _ := Provider{}.Commands(t.Context(), ws, provider.Options{})
	files := map[string]string{}
	for _, c := range cmds {
		files[filepath.Base(c.File)] = c.Directory
	}
	if files["main.c"] != root || files["util.c"] != root || files["greet.c"] != filepath.Join(root, "lib") {
		t.Fatalf("files %v (problems %v)", files, ws.Problems)
	}
	if ws.Startup != "demo" || ws.Targets[0].Artifact != filepath.Join(root, "build", "demo") {
		t.Fatalf("targets %+v", ws.Targets)
	}
	project := ws.Solution.Items[0]
	var names []string
	for _, c := range project.Children {
		names = append(names, c.Kind+":"+c.Name)
	}
	if !reflect.DeepEqual(names, []string{"filter:include", "filter:lib", "filter:src", "file:Makefile"}) {
		t.Fatalf("tree %q", names)
	}
}

func TestBuild_MakeItsTargetsAndClean(t *testing.T) {
	// Arrange
	ws := &model.Workspace{Root: "/w", Targets: []model.Target{{ID: "demo", Artifact: "/w/build/demo"}}}
	o := provider.Options{Settings: settings.From(map[string]string{"makeArgs": "DEBUG=1", "makePath": "make"})}
	if _, err := exec.LookPath("make"); err != nil {
		t.Skip("make is not installed")
	}

	// Act
	build, _ := Provider{}.Build(ws, o, provider.VerbBuild, "demo")
	rebuild, _ := Provider{}.Build(ws, o, provider.VerbRebuild, "")
	clean, _ := Provider{}.Build(ws, o, provider.VerbClean, "")
	_, configure := Provider{}.Build(ws, o, provider.VerbConfigure, "")

	// Assert
	if !reflect.DeepEqual(build.Args, []string{"DEBUG=1", "build/demo"}) || !reflect.DeepEqual(rebuild.Args, []string{"DEBUG=1", "-B"}) ||
		!reflect.DeepEqual(clean.Args, []string{"DEBUG=1", "clean"}) || configure == nil {
		t.Fatalf("build %q, rebuild %q, clean %q, configure %v", build.Args, rebuild.Args, clean.Args, configure)
	}
}
