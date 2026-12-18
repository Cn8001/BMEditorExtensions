package msbuild

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

// gameCopy is testdata's Game project in a folder of the test's own, with
// CRLF line ends as Visual Studio writes them.
func gameCopy(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Game")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Game.vcxproj", "Game.vcxproj.filters"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "vs-solution", "Game", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, "Game.vcxproj")
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// changed are the lines of after that before does not have, and of before
// that after does not have, each marked + or -.
func changed(before, after string) []string {
	count := func(s string) map[string]int {
		m := map[string]int{}
		for _, l := range strings.Split(s, "\n") {
			m[l]++
		}
		return m
	}
	b, a := count(before), count(after)
	var out []string
	for _, l := range strings.Split(after, "\n") {
		if b[l] > 0 {
			b[l]--
			continue
		}
		out = append(out, "+"+strings.TrimSuffix(l, "\r"))
	}
	for _, l := range strings.Split(before, "\n") {
		if a[l] > 0 {
			a[l]--
			continue
		}
		out = append(out, "-"+strings.TrimSuffix(l, "\r"))
	}
	return out
}

func TestAddFile_GoesWithItsKindAndFilter(t *testing.T) {
	// Arrange
	project := gameCopy(t)
	dir := filepath.Dir(project)
	vcx, filters := read(t, project), read(t, project+".filters")

	// Act
	if err := AddFile(project, filepath.Join(dir, "src", "enemy.cpp"), "Source Files"); err != nil {
		t.Fatal(err)
	}
	if err := AddFile(project, filepath.Join(dir, "src", "ai", "brain.h"), `Header Files\AI`); err != nil {
		t.Fatal(err)
	}

	// Assert: each in the group of its kind, CRLF, indented as the rest.
	gotVcx, gotFilters := read(t, project), read(t, project+".filters")
	if want := "    <ClCompile Include=\"src\\legacy.c\">\r\n      <ExcludedFromBuild Condition=\"'$(Configuration)'=='Release'\">true</ExcludedFromBuild>\r\n    </ClCompile>\r\n    <ClCompile Include=\"src\\enemy.cpp\" />\r\n  </ItemGroup>"; !strings.Contains(gotVcx, want) {
		t.Errorf("vcxproj:\n%s", gotVcx)
	}
	if want := "    <ClInclude Include=\"src\\player.h\" />\r\n    <ClInclude Include=\"src\\ai\\brain.h\" />\r\n  </ItemGroup>"; !strings.Contains(gotVcx, want) {
		t.Errorf("vcxproj:\n%s", gotVcx)
	}
	if d := changed(vcx, gotVcx); len(d) != 2 {
		t.Errorf("vcxproj changes: %q", d)
	}
	if want := "    <ClCompile Include=\"src\\enemy.cpp\">\r\n      <Filter>Source Files</Filter>\r\n    </ClCompile>\r\n  </ItemGroup>"; !strings.Contains(gotFilters, want) {
		t.Errorf("filters:\n%s", gotFilters)
	}
	if !regexp.MustCompile(`    <Filter Include="Header Files\\AI">\r\n      <UniqueIdentifier>\{[0-9a-f-]{36}\}</UniqueIdentifier>\r\n    </Filter>\r\n  </ItemGroup>`).MatchString(gotFilters) {
		t.Errorf("filters:\n%s", gotFilters)
	}
	if d := changed(filters, gotFilters); len(d) != 9 {
		t.Errorf("filters changes: %q", d)
	}
}

func TestRemoveFiles_TakesTheWholeElement(t *testing.T) {
	// Arrange
	project := gameCopy(t)
	dir := filepath.Dir(project)
	vcx := read(t, project)

	// Act
	if err := RemoveFiles(project, filepath.Join(dir, "src", "player.cpp"), filepath.Join(dir, "src", "player.h")); err != nil {
		t.Fatal(err)
	}

	// Assert: player.cpp's three lines go, and the header's group with
	// its only item.
	got := read(t, project)
	want := []string{
		`-    <ClCompile Include="src\player.cpp">`,
		`-      <PreprocessorDefinitions>PLAYER;%(PreprocessorDefinitions)</PreprocessorDefinitions>`,
		`-    </ClCompile>`,
		`-  <ItemGroup>`,
		`-    <ClInclude Include="src\player.h" />`,
		`-  </ItemGroup>`,
	}
	d := changed(vcx, got)
	slices.Sort(d)
	slices.Sort(want)
	if strings.Join(d, "\n") != strings.Join(want, "\n") {
		t.Errorf("changes:\n%s", strings.Join(d, "\n"))
	}
	filters := read(t, project+".filters")
	if strings.Contains(filters, "player") || !strings.Contains(filters, `src\main.cpp`) {
		t.Errorf("filters:\n%s", filters)
	}
}

func TestMoveFiles_RenamesAndRetypes(t *testing.T) {
	// Arrange
	project := gameCopy(t)
	dir := filepath.Dir(project)

	// Act: a header renamed, a C file renamed to a header, then the
	// folder they are in.
	for _, mv := range [][2]string{{"src/player.h", "src/hero.hpp"}, {"src/legacy.c", "src/legacy.h"}, {"src", "source"}} {
		if err := MoveFiles(project, filepath.Join(dir, filepath.FromSlash(mv[0])), filepath.Join(dir, filepath.FromSlash(mv[1]))); err != nil {
			t.Fatal(err)
		}
	}

	// Assert
	vcx, filters := read(t, project), read(t, project+".filters")
	for _, want := range []string{
		`<ClInclude Include="source\hero.hpp" />`,
		"<ClInclude Include=\"source\\legacy.h\">\r\n      <ExcludedFromBuild",
		`<ClCompile Include="source\main.cpp" />`,
	} {
		if !strings.Contains(vcx, want) {
			t.Errorf("vcxproj has no %s:\n%s", want, vcx)
		}
	}
	for _, want := range []string{
		`<ClInclude Include="source\legacy.h"><Filter>Source Files\Legacy</Filter></ClInclude>`,
		`<ClInclude Include="source\hero.hpp"><Filter>Header Files</Filter></ClInclude>`,
	} {
		if !strings.Contains(filters, want) {
			t.Errorf("filters has no %s:\n%s", want, filters)
		}
	}
	if strings.Contains(vcx+filters, `"src\`) {
		t.Errorf("src is still named")
	}
}

func TestSetFilter_MovesAFileBetweenFilters(t *testing.T) {
	// Arrange
	project := gameCopy(t)
	main := filepath.Join(filepath.Dir(project), "src", "main.cpp")
	vcx := read(t, project)

	// Act
	if err := SetFilter(project, main, "Header Files"); err != nil {
		t.Fatal(err)
	}
	inHeaders := read(t, project+".filters")
	if err := SetFilter(project, main, ""); err != nil {
		t.Fatal(err)
	}
	top := read(t, project+".filters")

	// Assert: only the .filters file changes.
	if !strings.Contains(inHeaders, "<ClCompile Include=\"src\\main.cpp\">\r\n      <Filter>Header Files</Filter>\r\n    </ClCompile>") {
		t.Errorf("under Header Files:\n%s", inHeaders)
	}
	if !strings.Contains(top, `<ClCompile Include="src\main.cpp" />`) || strings.Count(top, "main.cpp") != 1 {
		t.Errorf("at the top:\n%s", top)
	}
	if read(t, project) != vcx {
		t.Error("the vcxproj changed")
	}
}

func TestRenameFilter_RenamesWhatIsUnderIt(t *testing.T) {
	// Arrange
	project := gameCopy(t)

	// Act
	if err := RenameFilter(project, "Source Files", "Code"); err != nil {
		t.Fatal(err)
	}

	// Assert
	got := read(t, project+".filters")
	for _, want := range []string{`<Filter Include="Code"><UniqueIdentifier>{a}`, `<Filter Include="Code\Legacy"><UniqueIdentifier>{b}`, `<Filter>Code</Filter>`, `<Filter>Code\Legacy</Filter>`, `<Filter Include="Header Files">`} {
		if !strings.Contains(got, want) {
			t.Errorf("no %s:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Source Files") {
		t.Errorf("Source Files left:\n%s", got)
	}
}

func TestRemoveFilter_TakesItsFilesOut(t *testing.T) {
	// Arrange
	project := gameCopy(t)
	dir := filepath.Dir(project)

	// Act
	files, err := RemoveFilter(project, `Source Files\Legacy`)
	if err != nil {
		t.Fatal(err)
	}

	// Assert
	if len(files) != 1 || files[0] != filepath.Join(dir, "src", "legacy.c") {
		t.Errorf("files %q", files)
	}
	vcx, filters := read(t, project), read(t, project+".filters")
	if strings.Contains(vcx, "legacy") || strings.Contains(filters, "legacy") || strings.Contains(filters, "Legacy") {
		t.Errorf("legacy left:\n%s\n%s", vcx, filters)
	}
	if !strings.Contains(filters, `<Filter Include="Source Files">`) || !strings.Contains(vcx, `src\player.cpp`) {
		t.Errorf("too much went:\n%s\n%s", vcx, filters)
	}
}

func TestAddFile_ANewGroupWhenNoneHasTheKind(t *testing.T) {
	// Arrange: a project with no headers or filters, LF line ends.
	dir := t.TempDir()
	project := filepath.Join(dir, "Tool.vcxproj")
	body := "<Project>\n  <ItemGroup Label=\"ProjectConfigurations\">\n    <ProjectConfiguration Include=\"Debug|x64\" />\n  </ItemGroup>\n  <ItemGroup>\n    <ClCompile Include=\"main.cpp\" />\n  </ItemGroup>\n  <Import Project=\"$(VCTargetsPath)\\Microsoft.Cpp.targets\" />\n</Project>\n"
	if err := os.WriteFile(project, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	// Act
	if err := AddFile(project, filepath.Join(dir, "tool.h"), "Header Files"); err != nil {
		t.Fatal(err)
	}

	// Assert: after the group with items, no .filters made.
	want := "    <ClCompile Include=\"main.cpp\" />\n  </ItemGroup>\n  <ItemGroup>\n    <ClInclude Include=\"tool.h\" />\n  </ItemGroup>\n  <Import"
	if got := read(t, project); !strings.Contains(got, want) {
		t.Errorf("got:\n%s", got)
	}
	if _, err := os.Stat(project + ".filters"); !os.IsNotExist(err) {
		t.Error("a .filters file was made")
	}
}

func TestProvider_FiltersNameTheirFilterAndFolder(t *testing.T) {
	// Arrange
	root := fixture(t)

	// Act
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})

	// Assert: New File in Source Files goes beside its files, in src.
	if err != nil {
		t.Fatal(err)
	}
	var game *model.Item
	for _, it := range ws.Solution.Items {
		if it.Name == "Game" {
			game = it
		}
	}
	if game == nil || game.Dir != filepath.Join(root, "Game") {
		t.Fatalf("Game: %+v", game)
	}
	src := filepath.Join(root, "Game", "src")
	got := map[string]string{}
	var walk func(items []*model.Item)
	walk = func(items []*model.Item) {
		for _, it := range items {
			if it.Kind == model.KindFilter {
				got[it.Filter] = it.Dir
				if it.Linked {
					t.Errorf("%s is linked outside Unreal Engine", it.Filter)
				}
			}
			walk(it.Children)
		}
	}
	walk(game.Children)
	want := map[string]string{"Source Files": src, `Source Files\Legacy`: src, "Header Files": src}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q (all %v)", k, got[k], v, got)
		}
	}
}
