package fileops

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
)

// game is testdata's Game project, with its files, in a folder of the
// test's own.
func game(t *testing.T) (Ops, string) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "Game")
	for _, name := range []string{"Game.vcxproj", "Game.vcxproj.filters"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "vs-solution", "Game", name))
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, name), string(data))
	}
	for _, name := range []string{"main.cpp", "player.cpp", "player.h", "legacy.c"} {
		write(t, filepath.Join(dir, "src", name), "")
	}
	project := filepath.Join(dir, "Game.vcxproj")
	ws := &model.Workspace{System: "msbuild", Root: root, Solution: &model.Solution{Items: []*model.Item{{Kind: model.KindProject, Path: project, Dir: dir}}}}
	return Ops{WS: ws}, project
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestNewFile_InAFilterGoesBesideItsFiles(t *testing.T) {
	// Arrange
	ops, project := game(t)
	dir := filepath.Dir(project)
	sources := Node{Kind: "filter", Filter: "Source Files", Dir: filepath.Join(dir, "src"), Project: project}

	// Act
	path, err := ops.NewFile(sources, "enemy.cpp")

	// Assert
	if err != nil || path != filepath.Join(dir, "src", "enemy.cpp") || !exists(path) {
		t.Fatalf("%q %v", path, err)
	}
	if !strings.Contains(read(t, project), `<ClCompile Include="src\enemy.cpp" />`) {
		t.Error("not in the project")
	}
	if !strings.Contains(read(t, project+".filters"), "<ClCompile Include=\"src\\enemy.cpp\">\r\n      <Filter>Source Files</Filter>") {
		t.Error("not in its filter")
	}
	if _, err := ops.NewFile(sources, "enemy.cpp"); err == nil {
		t.Error("made twice")
	}
}

func TestNewFile_RefusesNamesThatLeaveTheFolder(t *testing.T) {
	// Arrange
	ops, project := game(t)
	top := Node{Kind: "project", Path: project, Dir: filepath.Dir(project), Project: project}

	// Act and Assert
	for _, name := range []string{"../x.cpp", `a\b.h`, "", "..", "x."} {
		if _, err := ops.NewFile(top, name); err == nil {
			t.Errorf("%q was made", name)
		}
	}
}

func TestNewFolder_InAProjectWithFiltersIsAFilter(t *testing.T) {
	// Arrange
	ops, project := game(t)
	headers := Node{Kind: "filter", Filter: "Header Files", Dir: filepath.Join(filepath.Dir(project), "src"), Project: project}

	// Act
	err := ops.NewFolder(headers, "AI")

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, project+".filters"), `<Filter Include="Header Files\AI">`) {
		t.Error("no filter")
	}
	if exists(filepath.Join(filepath.Dir(project), "src", "AI")) {
		t.Error("a folder was made")
	}
}

func TestRename_AFileOnDiskAndInItsProject(t *testing.T) {
	// Arrange
	ops, project := game(t)
	from := filepath.Join(filepath.Dir(project), "src", "player.h")

	// Act
	moved, err := ops.Rename(Node{Kind: "file", Path: from, Project: project}, "hero.h")

	// Assert
	to := filepath.Join(filepath.Dir(project), "src", "hero.h")
	if err != nil || len(moved) != 1 || moved[0] != (Renamed{from, to}) {
		t.Fatalf("%v %v", moved, err)
	}
	if exists(from) || !exists(to) || !strings.Contains(read(t, project), `src\hero.h`) || !strings.Contains(read(t, project+".filters"), `src\hero.h`) {
		t.Error("not renamed everywhere")
	}
}

func TestRename_AFilterLeavesTheFolder(t *testing.T) {
	// Arrange
	ops, project := game(t)
	src := filepath.Join(filepath.Dir(project), "src")

	// Act
	moved, err := ops.Rename(Node{Kind: "filter", Filter: `Source Files\Legacy`, Dir: src, Project: project}, "Old")

	// Assert
	if err != nil || moved != nil {
		t.Fatalf("%v %v", moved, err)
	}
	if !strings.Contains(read(t, project+".filters"), `<Filter>Source Files\Old</Filter>`) || !exists(src) {
		t.Error("not renamed as a filter")
	}
}

func TestDelete_AFilterKeepsItsFilesOnDisk(t *testing.T) {
	// Arrange
	ops, project := game(t)
	legacy := filepath.Join(filepath.Dir(project), "src", "legacy.c")

	// Act
	err := ops.Delete(Node{Kind: "filter", Filter: `Source Files\Legacy`, Project: project})

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if !exists(legacy) || strings.Contains(read(t, project), "legacy") {
		t.Error("not as Visual Studio's Remove")
	}
}

func TestDelete_AFileGoesFromDiskAndProject(t *testing.T) {
	// Arrange
	ops, project := game(t)
	main := filepath.Join(filepath.Dir(project), "src", "main.cpp")

	// Act
	err := ops.Delete(Node{Kind: "file", Path: main, Project: project})

	// Assert
	if err != nil || exists(main) || strings.Contains(read(t, project)+read(t, project+".filters"), "main.cpp") {
		t.Errorf("left: %v", err)
	}
}

func TestDelete_RefusesWhatIsOutsideTheFolder(t *testing.T) {
	// Arrange
	ops, _ := game(t)
	outside := filepath.Join(t.TempDir(), "keep.h")
	write(t, outside, "")

	// Act
	err := ops.Delete(Node{Kind: "file", Path: outside})

	// Assert
	if err == nil || !exists(outside) {
		t.Error("deleted")
	}
}

func TestMove_AFileBetweenFiltersStaysOnDisk(t *testing.T) {
	// Arrange
	ops, project := game(t)
	main := filepath.Join(filepath.Dir(project), "src", "main.cpp")

	// Act
	moved, err := ops.Move(Node{Kind: "file", Path: main, Project: project}, Node{Kind: "filter", Filter: "Header Files", Project: project})

	// Assert
	if err != nil || moved != nil || !exists(main) {
		t.Fatalf("%v %v", moved, err)
	}
	if !strings.Contains(read(t, project+".filters"), "<ClCompile Include=\"src\\main.cpp\">\r\n      <Filter>Header Files</Filter>") {
		t.Error("not in Header Files")
	}
}

func TestMove_AFilterIntoItselfIsRefused(t *testing.T) {
	// Arrange
	ops, project := game(t)

	// Act
	_, err := ops.Move(Node{Kind: "filter", Filter: "Source Files", Project: project}, Node{Kind: "filter", Filter: `Source Files\Legacy`, Project: project})

	// Assert
	if err == nil {
		t.Error("moved into itself")
	}
}

func TestMove_OnDiskWhereFoldersAreTheTree(t *testing.T) {
	// Arrange: a CMake or loose folder, no Visual Studio project.
	root := t.TempDir()
	write(t, filepath.Join(root, "src", "a.c"), "")
	write(t, filepath.Join(root, "lib", "keep"), "")
	ops := Ops{WS: &model.Workspace{System: "loose", Root: root, Solution: &model.Solution{}}}
	src := Node{Kind: "filter", Dir: filepath.Join(root, "src"), Project: root}
	lib := Node{Kind: "filter", Dir: filepath.Join(root, "lib"), Project: root}

	// Act
	moved, err := ops.Move(Node{Kind: "file", Path: filepath.Join(root, "src", "a.c"), Project: root}, lib)
	if err != nil {
		t.Fatal(err)
	}
	_, intoItself := ops.Move(lib, Node{Kind: "filter", Dir: filepath.Join(root, "lib", "x"), Project: root})
	renamed, err := ops.Rename(src, "source")

	// Assert
	if len(moved) != 1 || moved[0].To != filepath.Join(root, "lib", "a.c") || !exists(moved[0].To) {
		t.Errorf("moved %v", moved)
	}
	if intoItself == nil {
		t.Error("a folder went into itself")
	}
	if err != nil || !exists(filepath.Join(root, "source")) || len(renamed) != 1 {
		t.Errorf("renamed %v %v", renamed, err)
	}
}

func TestMove_ALinkedFilterMovesItsFolder(t *testing.T) {
	// Arrange: Unreal Engine's filters are their folders.
	ops, project := game(t)
	dir := filepath.Dir(project)
	write(t, filepath.Join(dir, "src", "ai", "brain.h"), "")
	if _, err := ops.NewFile(Node{Kind: "filter", Filter: "Header Files", Dir: filepath.Join(dir, "src"), Project: project}, "x.h"); err != nil {
		t.Fatal(err)
	}
	if err := ops.NewFolder(Node{Kind: "filter", Filter: "Header Files", Dir: filepath.Join(dir, "src"), Linked: true, Project: project}, "Private"); err != nil {
		t.Fatal(err)
	}
	header := Node{Kind: "file", Path: filepath.Join(dir, "src", "x.h"), Project: project}
	private := Node{Kind: "filter", Filter: `Header Files\Private`, Dir: filepath.Join(dir, "src", "Private"), Linked: true, Project: project}

	// Act
	moved, err := ops.Move(header, private)

	// Assert
	if err != nil || len(moved) != 1 || !exists(filepath.Join(dir, "src", "Private", "x.h")) {
		t.Fatalf("%v %v", moved, err)
	}
	if !strings.Contains(read(t, project+".filters"), "<ClInclude Include=\"src\\Private\\x.h\">\r\n      <Filter>Header Files\\Private</Filter>") {
		t.Errorf("filters:\n%s", read(t, project+".filters"))
	}
}
