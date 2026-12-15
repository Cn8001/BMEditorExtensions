package lsp

import (
	"os"
	"path/filepath"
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

func TestDrivers_TheFileBesideTheDatabaseNotTheDatabase(t *testing.T) {
	// Arrange: a database as big as Unreal's, which is not read, and the
	// compilers the backend wrote beside it.
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, compdb.Name))
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString(`[{"directory":"/w","file":"/w/a.c","arguments":["/usr/bin/gcc","-c","/w/a.c"]}`)
	f.Truncate(256 << 20)
	f.Close()
	if _, err := compdb.WriteDrivers(dir, []string{"/opt/arm/bin/arm-none-eabi-gcc"}); err != nil {
		t.Fatal(err)
	}

	// Act
	start := time.Now()
	got := drivers(dir)

	// Assert
	if !slices.Equal(got, []string{"/opt/arm/bin/arm-none-eabi-gcc"}) || time.Since(start) > time.Second {
		t.Fatalf("drivers %q in %v", got, time.Since(start))
	}
}

func TestDrivers_NoneForADatabaseAnOlderVersionWrote(t *testing.T) {
	// Arrange: a database without the compilers beside it.
	dir := t.TempDir()
	if _, err := compdb.Write(dir, []model.Command{{Directory: "/w", File: "/w/a.c", Arguments: []string{"/usr/bin/gcc", "-c", "/w/a.c"}}}); err != nil {
		t.Fatal(err)
	}

	// Act
	got := drivers(dir)

	// Assert
	if got != nil {
		t.Fatalf("drivers %q", got)
	}
}
