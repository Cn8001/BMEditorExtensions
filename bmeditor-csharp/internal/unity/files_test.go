package unity

import (
	"os"
	"path/filepath"
	"testing"
)

func unityProject(t *testing.T) Workspace {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Assets", "Scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "Assets", "Scripts.meta"), []byte("guid: x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return Workspace{Root: root, Kind: "unity"}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestRenameAsset_TakesItsMetaAlong(t *testing.T) {
	// Arrange
	w := unityProject(t)
	script := filepath.Join(w.Root, "Assets", "Scripts", "Player.cs")
	_ = os.WriteFile(script, []byte("class Player {}"), 0o644)
	_ = os.WriteFile(script+".meta", []byte("guid: abc\n"), 0o644)

	// Act
	to, err := RenameAsset(w, script, "Hero.cs")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if to != filepath.Join(w.Root, "Assets", "Scripts", "Hero.cs") || !exists(to) || !exists(to+".meta") {
		t.Fatalf("renamed to %s; the script and its .meta should be there", to)
	}
	if exists(script) || exists(script+".meta") {
		t.Error("the old names should be gone")
	}
}

func TestRenameAsset_RefusesANameThatLeavesTheFolder(t *testing.T) {
	// Arrange
	w := unityProject(t)
	script := filepath.Join(w.Root, "Assets", "Scripts", "Player.cs")
	_ = os.WriteFile(script, nil, 0o644)

	// Act
	_, err := RenameAsset(w, script, "../Player.cs")

	// Assert
	if err == nil || !exists(script) {
		t.Fatalf("err = %v; the script should stay where it is", err)
	}
}

func TestDeleteAsset_DeletesAFolderAndItsMeta(t *testing.T) {
	// Arrange
	w := unityProject(t)
	dir := filepath.Join(w.Root, "Assets", "Scripts")
	_ = os.WriteFile(filepath.Join(dir, "Player.cs"), nil, 0o644)

	// Act
	err := DeleteAsset(w, dir)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if exists(dir) || exists(dir+".meta") {
		t.Error("the folder and its .meta should be gone")
	}
	if err := DeleteAsset(w, w.Root); err == nil || !exists(w.Root) {
		t.Errorf("deleting the open folder itself: err = %v, want refused", err)
	}
}

func TestNewFolder_WritesAMetaWhereUnityImports(t *testing.T) {
	// Arrange
	w := unityProject(t)
	scripts := filepath.Join(w.Root, "Assets", "Scripts")

	// Act
	path, err := NewFolder(w, scripts, "AI", true)
	outside, err2 := NewFolder(w, w.Root, "Tools", true)

	// Assert
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	if !exists(path) || !exists(path+".meta") {
		t.Error("a folder in Assets should get its .meta")
	}
	if !exists(outside) || exists(outside+".meta") {
		t.Error("a folder Unity does not import should get none")
	}
}

func TestNewFile_WritesAnEmptyFileAndItsMetaWhereUnityImports(t *testing.T) {
	// Arrange
	w := unityProject(t)
	scripts := filepath.Join(w.Root, "Assets", "Scripts")

	// Act
	path, err := NewFile(w, scripts, "notes.txt", true)
	outside, err2 := NewFile(w, w.Root, "README.md", true)
	_, again := NewFile(w, scripts, "notes.txt", true)

	// Assert
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	if data, err := os.ReadFile(path); err != nil || len(data) != 0 {
		t.Errorf("the new file should be there and empty: %q, %v", data, err)
	}
	if !exists(path + ".meta") {
		t.Error("a file in Assets should get its .meta")
	}
	if !exists(outside) || exists(outside+".meta") {
		t.Error("a file Unity does not import should get none")
	}
	if again == nil {
		t.Error("a name that is there already should be refused")
	}
}

func TestMoveAsset_TakesItsMetaAlong(t *testing.T) {
	// Arrange
	w := unityProject(t)
	scripts := filepath.Join(w.Root, "Assets", "Scripts")
	ai := filepath.Join(scripts, "AI")
	_ = os.Mkdir(ai, 0o755)
	_ = os.WriteFile(ai+".meta", []byte("guid: ai\n"), 0o644)
	script := filepath.Join(scripts, "Enemy.cs")
	_ = os.WriteFile(script, []byte("class Enemy {}"), 0o644)
	_ = os.WriteFile(script+".meta", []byte("guid: abc\n"), 0o644)

	// Act
	to, err := MoveAsset(w, script, ai)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if to != filepath.Join(ai, "Enemy.cs") || !exists(to) || !exists(to+".meta") {
		t.Fatalf("moved to %s; the script and its .meta should be there", to)
	}
	if exists(script) || exists(script+".meta") {
		t.Error("the old place should be empty")
	}
}

func TestMoveAsset_MovesAFolderWithWhatIsInIt(t *testing.T) {
	// Arrange
	w := unityProject(t)
	scripts := filepath.Join(w.Root, "Assets", "Scripts")
	art := filepath.Join(w.Root, "Assets", "Art")
	_ = os.Mkdir(art, 0o755)
	_ = os.WriteFile(filepath.Join(scripts, "Player.cs"), nil, 0o644)

	// Act
	to, err := MoveAsset(w, scripts, art)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(to, "Player.cs")) || !exists(to+".meta") {
		t.Errorf("the folder, what is in it and its .meta should be in %s", art)
	}
}

func TestMoveAsset_Refuses(t *testing.T) {
	// Arrange
	w := unityProject(t)
	assets := filepath.Join(w.Root, "Assets")
	scripts := filepath.Join(assets, "Scripts")
	inner := filepath.Join(scripts, "AI")
	other := filepath.Join(assets, "Other")
	_ = os.MkdirAll(inner, 0o755)
	_ = os.MkdirAll(filepath.Join(other, "Scripts"), 0o755)
	script := filepath.Join(scripts, "Player.cs")
	_ = os.WriteFile(script, nil, 0o644)
	away := t.TempDir()

	cases := []struct {
		name      string
		path, dir string
	}{
		{"outside the open folder", script, away},
		{"from outside the open folder", away, scripts},
		{"into itself", scripts, scripts},
		{"into a folder under itself", scripts, inner},
		{"onto a name that is there", scripts, other},
		{"to its own folder", script, scripts},
		{"into a file", inner, script},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// Act
			_, err := MoveAsset(w, c.path, c.dir)

			// Assert
			if err == nil {
				t.Fatalf("MoveAsset(%s, %s) should be refused", c.path, c.dir)
			}
			if !exists(script) || !exists(inner) || !exists(scripts+".meta") {
				t.Error("nothing should have moved")
			}
		})
	}
}
