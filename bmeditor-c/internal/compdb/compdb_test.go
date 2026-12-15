package compdb

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"bmeditor-c/internal/model"
)

func TestRender_GNU(t *testing.T) {
	// Arrange
	u := model.Unit{File: "/w/src/main.cpp", Dir: "/w", Lang: model.Cpp, Standard: "c++latest", Defines: []string{"_DEBUG", "UNICODE=1"},
		Includes: []string{"/w/include"}, System: []string{"/sdk/include"}, Forced: []string{"/w/pch.h"}, Extra: []string{"-Wall"}}

	// Act
	got := Render(u, GNU, "").Arguments

	// Assert
	want := []string{Host(model.Cpp), "-x", "c++", "-std=c++2c", "-D_DEBUG", "-DUNICODE=1", "-I/w/include", "-isystem", "/sdk/include", "-include", "/w/pch.h", "-Wall", "-c", "/w/src/main.cpp"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestHost_IsGCCWhereThereIsOne(t *testing.T) {
	_, gpp := exec.LookPath("g++")
	_, gcc := exec.LookPath("gcc")
	cpp, c := Host(model.Cpp), Host(model.C)
	switch {
	case runtime.GOOS == "windows":
		if cpp != "clang++" || c != "clang" {
			t.Fatalf("on Windows %q %q", cpp, c)
		}
	case (gpp == nil) != (cpp == "g++") || (gcc == nil) != (c == "gcc"):
		t.Fatalf("g++ found: %v, gcc found: %v; host %q %q", gpp == nil, gcc == nil, cpp, c)
	}
}

func TestRender_AHeaderInAC_OnlyFolderIsC(t *testing.T) {
	got := Render(model.Unit{File: "/w/list.h", Dir: "/w", Lang: model.C, Header: true}, GNU, "/usr/bin/gcc").Arguments
	want := []string{"/usr/bin/gcc", "-x", "c-header", "-c", "/w/list.h"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestRender_MSVC(t *testing.T) {
	// Arrange
	u := model.Unit{File: `C:\w\main.cpp`, Dir: `C:\w`, Lang: model.Cpp, Standard: "c++23", Defines: []string{"WIN32"},
		Includes: []string{`C:\w\inc`}, System: []string{`C:\VS\include`}, Forced: []string{`C:\w\pch.h`}}

	// Act
	got := Render(u, MSVC, "").Arguments

	// Assert
	want := []string{"clang-cl", "--driver-mode=cl", "/TP", "/std:c++latest", "/DWIN32", `/IC:\w\inc`, `/imsvcC:\VS\include`, `/FIC:\w\pch.h`, "/c", `C:\w\main.cpp`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %q\nwant %q", got, want)
	}
}

func TestWrite_LeavesAnUnchangedDatabaseAlone(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	cmds := []model.Command{{Directory: "/w", File: "/w/a.c", Arguments: []string{"cc", "-c", "/w/a.c"}}}

	// Act
	first, err1 := Write(dir, cmds)
	second, err2 := Write(dir, cmds)
	back, err3 := Read(filepath.Join(dir, Name))

	// Assert
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatal(err1, err2, err3)
	}
	if !first || second {
		t.Fatalf("changed: first %v, second %v", first, second)
	}
	if !reflect.DeepEqual(back, cmds) {
		t.Fatalf("read back %+v", back)
	}
}

func TestRead_TakesTheCommandFormToo(t *testing.T) {
	// Arrange
	path := filepath.Join(t.TempDir(), Name)
	os.WriteFile(path, []byte(`[{"directory":"/w","file":"a.c","command":"cc -DNAME=\"a b\" -I/w/my\\ dir -c a.c"}]`), 0o644)

	// Act
	cmds, err := Read(path)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"cc", `-DNAME=a b`, "-I/w/my dir", "-c", "a.c"}
	if !reflect.DeepEqual(cmds[0].Arguments, want) {
		t.Fatalf("got %q", cmds[0].Arguments)
	}
}

func TestSplitCommand_KeepsWindowsPaths(t *testing.T) {
	got := SplitCommand(`cl.exe /IC:\src\inc "C:\Program Files\x.h" /c C:\src\a.cpp`)
	want := []string{"cl.exe", `/IC:\src\inc`, `C:\Program Files\x.h`, "/c", `C:\src\a.cpp`}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestDrivers_AbsoluteOnceWithoutMSVCs(t *testing.T) {
	// Arrange
	if runtime.GOOS == "windows" {
		t.Skip("the paths are Unix ones")
	}
	cmds := []model.Command{
		{Arguments: []string{"/opt/arm/bin/arm-none-eabi-gcc", "-c", "/w/a.c"}},
		{Arguments: []string{"/opt/arm/bin/arm-none-eabi-gcc", "-c", "/w/b.c"}},
		{Arguments: []string{"sh", "-c", "/w/c.c"}},
		{Arguments: []string{"no-such-compiler-here", "-c", "/w/d.c"}},
		{Arguments: []string{"/x/clang-cl", "/c", "/w/e.cpp"}},
		{},
	}

	// Act
	got := Drivers(cmds, exec.LookPath)

	// Assert
	if len(got) != 2 || got[0] != "/opt/arm/bin/arm-none-eabi-gcc" || filepath.Base(got[1]) != "sh" {
		t.Fatalf("drivers %q", got)
	}
}

func TestDrivers_LooksUpEachNameOnce(t *testing.T) {
	// Arrange: as an Unreal solution's database, each command naming
	// clang-cl without a folder; and a name PATH does not have.
	var cmds []model.Command
	for i := 0; i < 1000; i++ {
		cmds = append(cmds,
			model.Command{Arguments: []string{"clang-cl", "/c", "/w/a.cpp"}},
			model.Command{Arguments: []string{"no-such-compiler-here", "-c", "/w/b.c"}})
	}
	calls := map[string]int{}
	look := func(name string) (string, error) { calls[name]++; return exec.LookPath(name) }

	// Act
	Drivers(cmds, look)

	// Assert
	if calls["clang-cl"] != 1 || calls["no-such-compiler-here"] != 1 {
		t.Fatalf("lookups %v, want one a name", calls)
	}
}

func TestWriteDrivers_ReadBackAndLeftAloneWhenUnchanged(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	drivers := []string{"/opt/arm/bin/arm-none-eabi-gcc", "/usr/bin/g++"}

	// Act
	first, err1 := WriteDrivers(dir, drivers)
	second, err2 := WriteDrivers(dir, drivers)
	none, err3 := WriteDrivers(t.TempDir(), nil)
	back := ReadDrivers(dir)

	// Assert
	if err1 != nil || err2 != nil || err3 != nil {
		t.Fatal(err1, err2, err3)
	}
	if !first || second || !none {
		t.Fatalf("changed: first %v, second %v, none %v", first, second, none)
	}
	if !reflect.DeepEqual(back, drivers) {
		t.Fatalf("read back %q", back)
	}
	if ReadDrivers(t.TempDir()) != nil {
		t.Fatal("drivers without a file")
	}
}
