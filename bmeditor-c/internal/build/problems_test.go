package build

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func parse(dir, out string) []string {
	p := NewParser(dir, "test")
	var all []Problem
	for line := range strings.SplitSeq(out, "\n") {
		all = append(all, p.Line(line)...)
	}
	all = append(all, p.Flush()...)
	var got []string
	for _, pr := range all {
		got = append(got, fmt.Sprintf("%s:%d:%d %s %s", filepath.ToSlash(pr.File), pr.Line, pr.Col, pr.Severity, pr.Message))
	}
	return got
}

// The outputs below are what gcc 13, clang 18, GNU make and CMake 3.28
// printed; MSBuild's is from a Visual Studio 2022 build.

func TestParser_GCCUnderMakeFollowsItsFolders(t *testing.T) {
	// Arrange
	out := `make -C sub
make[1]: Entering directory '/w/sub'
gcc -Wall -o app main.c
main.c: In function ‘main’:
main.c:2:25: error: ‘y’ undeclared (first use in this function)
    2 | int main(void){ int x = y; undefined_fn(); return 0; }
      |                         ^
main.c:2:25: note: each undeclared identifier is reported only once for each function it appears in
main.c:2:28: warning: implicit declaration of function ‘undefined_fn’ [-Wimplicit-function-declaration]
In file included from main.c:1:
h.h: At top level:
h.h:1:12: warning: ‘unused’ defined but not used [-Wunused-function]
make[1]: *** [Makefile:2: app] Error 1
make[1]: Leaving directory '/w/sub'
make: *** [Makefile:2: all] Error 2
../top.c:7: warning: no column
`

	// Act
	got := parse("/w", out)

	// Assert
	want := []string{
		"/w/sub/main.c:2:25 error ‘y’ undeclared (first use in this function)",
		"/w/sub/main.c:2:25 info each undeclared identifier is reported only once for each function it appears in",
		"/w/sub/main.c:2:28 warning implicit declaration of function ‘undefined_fn’ [-Wimplicit-function-declaration]",
		"/w/sub/h.h:1:12 warning ‘unused’ defined but not used [-Wunused-function]",
		"/top.c:7:1 warning no column",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problems\n got %q\nwant %q", got, want)
	}
}

func TestParser_ClangAndTheLinker(t *testing.T) {
	// Arrange
	out := `sub/main.c:2:25: error: use of undeclared identifier 'y'
    2 | int main(void){ int x = y; undefined_fn(); return 0; }
      |                         ^
2 errors generated.
/usr/bin/ld: /tmp/ccVNo75M.o: in function ` + "`main':" + `
l.c:(.text+0x9): undefined reference to ` + "`f'" + `
/usr/bin/ld: lib.a(x.o):(.text+0x1): multiple definition of ` + "`g'" + `
collect2: error: ld returned 1 exit status`

	// Act
	got := parse("/w", out)

	// Assert
	want := []string{
		"/w/sub/main.c:2:25 error use of undeclared identifier 'y'",
		"/w/l.c:1:1 error undefined reference to `f'",
		":0:0 error multiple definition of `g'",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problems\n got %q\nwant %q", got, want)
	}
}

func TestParser_MSBuildAndCl(t *testing.T) {
	// Arrange
	out := `  main.cpp
C:\src\Game\src\main.cpp(12,5): error C2065: 'y': undeclared identifier [C:\src\Game\Game.vcxproj]
C:\src\Game\src\player.h(4): warning C4244: 'argument': conversion from 'double' to 'int', possible loss of data [C:\src\Game\Game.vcxproj]
C:\src\Game\src\main.cpp(12,5): error C2065: 'y': undeclared identifier [C:\src\Game\Game.vcxproj]
main.obj : error LNK2019: unresolved external symbol "void __cdecl f(void)" (?f@@YAXXZ) referenced in function main [C:\src\Game\Game.vcxproj]
LINK : fatal error LNK1104: cannot open file 'kernel32.lib'
  3>C:\src\Core\core.cpp(1,1): fatal error C1083: Cannot open include file: 'x.h': No such file or directory`

	// Act
	got := parse(`C:\src`, out)

	// Assert
	want := []string{
		"C:/src/Game/src/main.cpp:12:5 error C2065: 'y': undeclared identifier",
		"C:/src/Game/src/player.h:4:1 warning C4244: 'argument': conversion from 'double' to 'int', possible loss of data",
		`C:/src/Game/Game.vcxproj:1:1 error LNK2019: unresolved external symbol "void __cdecl f(void)" (?f@@YAXXZ) referenced in function main`,
		":0:0 error LNK1104: cannot open file 'kernel32.lib'",
		"C:/src/Core/core.cpp:1:1 error C1083: Cannot open include file: 'x.h': No such file or directory",
	}
	if filepath.Separator == '/' {
		// Clean leaves a Windows path's backslashes on Linux.
		for i, w := range want {
			want[i] = strings.Replace(w, "C:/", `C:\`, 1)
		}
		for i := range got {
			got[i] = strings.ReplaceAll(got[i], `\`, "/")
			want[i] = strings.ReplaceAll(want[i], `\`, "/")
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problems\n got %q\nwant %q", got, want)
	}
}

func TestParser_CMakeMessagesAndTheirIndentedLines(t *testing.T) {
	// Arrange
	out := `-- Detecting C compile features - done
CMake Warning at CMakeLists.txt:4 (message):
  watch out

    second line


-- Configuring done (0.4s)
CMake Error at app/CMakeLists.txt:3 (add_executable):
  Cannot find source file:

    nope.c


CMake Error: The source directory "/nowhere" does not exist.
CMake Error in CMakeLists.txt:
  No SOURCES given to target: x
CMake Generate step failed.  Build files cannot be regenerated correctly.`

	// Act
	got := parse("/w", out)

	// Assert
	want := []string{
		"/w/CMakeLists.txt:4:1 warning watch out second line",
		"/w/app/CMakeLists.txt:3:1 error Cannot find source file: nope.c",
		`:0:1 error The source directory "/nowhere" does not exist.`,
		"/w/CMakeLists.txt:1:1 error No SOURCES given to target: x",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("problems\n got %q\nwant %q", got, want)
	}
}
