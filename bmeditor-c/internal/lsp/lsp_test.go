package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/settings"
)

func TestArgs_FromTheSettings(t *testing.T) {
	// Arrange
	s := settings.Defaults()
	s.ClangTidy, s.HeaderInsertion = true, "iwyu"

	// Act
	args := Args(s, "/db", []string{"/usr/bin/arm-none-eabi-gcc", "/usr/bin/g++"})

	// Assert
	want := []string{"--compile-commands-dir=/db", "--background-index", "--header-insertion=iwyu", "--header-insertion-decorators=false", "--completion-style=detailed",
		"--clang-tidy=true", "--log=error", "--query-driver=/usr/bin/arm-none-eabi-gcc,/usr/bin/g++"}
	if !slices.Equal(args, want) {
		t.Fatalf("args\n got %q\nwant %q", args, want)
	}
}

func TestArgs_TheUsersOwnReplaceTheSameFlag(t *testing.T) {
	// Arrange
	s := settings.Defaults()
	s.ClangdArgs = []string{"--log=verbose", "-j=4", "--background-index=false"}

	// Act
	args := Args(s, "/db", nil)

	// Assert
	want := []string{"--compile-commands-dir=/db", "--header-insertion=never", "--header-insertion-decorators=false", "--completion-style=detailed", "--clang-tidy=false",
		"--log=verbose", "-j=4", "--background-index=false"}
	if !slices.Equal(args, want) {
		t.Fatalf("args\n got %q\nwant %q", args, want)
	}
}

func TestDrivers_AbsoluteAndOnce(t *testing.T) {
	// Arrange
	if runtime.GOOS == "windows" {
		t.Skip("the paths are Unix ones")
	}
	dir := t.TempDir()
	cmds := []model.Command{
		{Directory: "/w", File: "/w/a.c", Arguments: []string{"/opt/arm/bin/arm-none-eabi-gcc", "-c", "/w/a.c"}},
		{Directory: "/w", File: "/w/b.c", Arguments: []string{"/opt/arm/bin/arm-none-eabi-gcc", "-c", "/w/b.c"}},
		{Directory: "/w", File: "/w/c.c", Arguments: []string{"sh", "-c", "/w/c.c"}},
		{Directory: "/w", File: "/w/d.c", Arguments: []string{"no-such-compiler-here", "-c", "/w/d.c"}},
		{Directory: "/w", File: "/w/e.cpp", Arguments: []string{"/x/clang-cl", "/c", "/w/e.cpp"}},
	}
	if _, err := compdb.Write(dir, cmds); err != nil {
		t.Fatal(err)
	}

	// Act
	got := drivers(dir)

	// Assert
	if len(got) != 2 || got[0] != "/opt/arm/bin/arm-none-eabi-gcc" || filepath.Base(got[1]) != "sh" {
		t.Fatalf("drivers %q", got)
	}
}

func TestDrivers_LooksUpEachNameOnce(t *testing.T) {
	// Arrange: as an Unreal solution's database, each command naming
	// clang-cl without a folder; and a name PATH does not have.
	dir := t.TempDir()
	var cmds []model.Command
	for i := 0; i < 1000; i++ {
		cmds = append(cmds,
			model.Command{Directory: "/w", File: "/w/a.cpp", Arguments: []string{"clang-cl", "/c", "/w/a.cpp"}},
			model.Command{Directory: "/w", File: "/w/b.c", Arguments: []string{"no-such-compiler-here", "-c", "/w/b.c"}})
	}
	if _, err := compdb.Write(dir, cmds); err != nil {
		t.Fatal(err)
	}
	calls := map[string]int{}
	real := lookPath
	lookPath = func(name string) (string, error) { calls[name]++; return real(name) }
	t.Cleanup(func() { lookPath = real })

	// Act
	drivers(dir)

	// Assert
	if calls["clang-cl"] != 1 || calls["no-such-compiler-here"] != 1 {
		t.Fatalf("lookups %v, want one a name", calls)
	}
}

func TestRootOf_TheEditorsFolder(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	byURI := []byte(`{"id":1,"method":"initialize","params":{"rootUri":"` + uri(dir) + `"}}`)
	byFolder := []byte(`{"id":1,"method":"initialize","params":{"workspaceFolders":[{"uri":"` + uri(dir) + `","name":"x"}]}}`)
	byPath := []byte(`{"id":1,"method":"initialize","params":{"rootPath":"/legacy"}}`)

	// Act + Assert
	if rootOf(byURI) != dir || rootOf(byFolder) != dir || rootOf(byPath) != "/legacy" || rootOf([]byte("{}")) != "" {
		t.Fatalf("roots %q %q %q", rootOf(byURI), rootOf(byFolder), rootOf(byPath))
	}
}

func TestDrivers_LeavesAHugeDatabaseToClangd(t *testing.T) {
	// Arrange: as big as one an older version wrote for Unreal's engine.
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, compdb.Name))
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`[{"directory":"/w","file":"/w/a.c","arguments":["/usr/bin/gcc","-c","/w/a.c"]}`)
	f.Truncate(maxDriversRead + 1)
	f.Close()

	// Act
	start := time.Now()
	got := drivers(dir)

	// Assert
	if got != nil || time.Since(start) > time.Second {
		t.Fatalf("drivers read it: %q in %v", got, time.Since(start))
	}
}
