package providers

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/settings"
)

func testdata(name string) string {
	root, _ := filepath.Abs(filepath.Join("..", "..", "testdata", name))
	return root
}

func TestOpen_PicksTheSystemThatFits(t *testing.T) {
	// Arrange
	loose := t.TempDir()
	if err := os.WriteFile(filepath.Join(loose, "main.c"), []byte("int main(void){return 0;}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		testdata("vs-solution"):   "msbuild",
		testdata("cmake-project"): "cmake",
		loose:                     "loose",
	}
	if _, err := exec.LookPath("make"); err == nil {
		cases[testdata("make-project")] = "make"
	}

	for root, want := range cases {
		// Act
		ws, p, err := Open(context.Background(), root, settings.Defaults())

		// Assert
		if err != nil {
			t.Fatalf("%s: %v", root, err)
		}
		if p.ID() != want || ws.System != want {
			t.Errorf("%s: provider %s, workspace %s, want %s", filepath.Base(root), p.ID(), ws.System, want)
		}
	}
}

func TestOpen_TheSettingsNameTheSystem(t *testing.T) {
	// Arrange
	s := settings.Defaults()
	s.System = "loose"

	// Act
	ws, _, err := Open(context.Background(), testdata("cmake-project"), s)
	_, _, none := Open(context.Background(), t.TempDir(), settings.Defaults())
	s.System = "scons"
	_, _, unknown := Open(context.Background(), t.TempDir(), s)

	// Assert
	if err != nil || ws.System != "loose" {
		t.Fatalf("system %v %v", ws, err)
	}
	if !errors.Is(none, ErrNoProject) || !errors.Is(unknown, ErrNoProject) {
		t.Fatalf("an empty folder %v, an unknown system %v", none, unknown)
	}
}

func TestRegenerate_WritesOutsideTheProjectOnce(t *testing.T) {
	// Arrange
	root := testdata("vs-solution")
	data := t.TempDir()
	ws, p, err := Open(context.Background(), root, settings.Defaults())
	if err != nil {
		t.Fatal(err)
	}

	// Act
	dir, first, err1 := Regenerate(context.Background(), p, ws, settings.Defaults(), data)
	_, second, err2 := Regenerate(context.Background(), p, ws, settings.Defaults(), data)

	// Assert
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if !first || second {
		t.Fatalf("changed %v then %v", first, second)
	}
	if dir != settings.Folder(data, root) {
		t.Fatalf("dir %s", dir)
	}
	cmds, err := compdb.Read(filepath.Join(dir, compdb.Name))
	if err != nil || len(cmds) == 0 {
		t.Fatalf("database %d commands, %v", len(cmds), err)
	}
	if _, err := os.Stat(filepath.Join(root, compdb.Name)); err == nil {
		t.Fatal("the database was written into the project")
	}
}
