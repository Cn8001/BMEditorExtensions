package msbuild

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

func unrealFixture(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "unreal-project"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func find(items []*model.Item, name string) *model.Item {
	for _, it := range items {
		if it.Name == name {
			return it
		}
		if found := find(it.Children, name); found != nil {
			return found
		}
	}
	return nil
}

func TestUnreal_TheEngineIsReadOnlyWhenOpened(t *testing.T) {
	// Arrange
	root := unrealFixture(t)
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	engine, game := find(ws.Solution.Items, "UE5"), find(ws.Solution.Items, "Game")
	cmds, err := Provider{}.Commands(t.Context(), ws, provider.Options{})
	if err != nil {
		t.Fatal(err)
	}
	items, err := Provider{}.Items(t.Context(), ws, engine.Path)

	// Assert
	if err != nil {
		t.Fatal(err)
	}
	if engine == nil || !engine.Deferred || len(engine.Children) != 0 || engine.Project == nil {
		t.Fatalf("the engine project %+v", engine)
	}
	if game == nil || game.Deferred || len(game.Children) == 0 {
		t.Fatalf("the game project %+v", game)
	}
	if len(cmds) != 1 || filepath.Base(cmds[0].File) != "Game.cpp" {
		t.Fatalf("the database has the engine's files: %+v", cmds)
	}
	var names []string
	var walk func([]*model.Item)
	walk = func(items []*model.Item) {
		for _, it := range items {
			if it.Kind == model.KindFile {
				names = append(names, it.Name)
			}
			walk(it.Children)
		}
	}
	walk(items)
	if !reflect.DeepEqual(names, []string{"Core.cpp", "CoreMinimal.h"}) {
		t.Fatalf("the engine's files when opened %q", names)
	}
	for _, id := range []string{"UE5", "Game"} {
		if _, err := (Provider{}).Items(t.Context(), ws, filepath.Join(root, "Intermediate", "ProjectFiles", id+".vcxproj")); (err == nil) != (id == "UE5") {
			t.Errorf("Items of %s: %v", id, err)
		}
	}
}

func TestUnreal_TheGameCompilesAsUnrealBuildsIt(t *testing.T) {
	// Arrange
	root := unrealFixture(t)
	p, err := LoadProject(filepath.Join(root, "Intermediate", "ProjectFiles", "Game.vcxproj"), Global{Configuration: "Development_Editor|x64", SolutionPath: filepath.Join(root, "Game.sln")})
	if err != nil {
		t.Fatal(err)
	}

	// Act
	msvc, gnu := p.Units(true)[0], p.Units(false)[0]

	// Assert
	if msvc.Standard != "c++20" || !reflect.DeepEqual(msvc.Extra, []string{"/permissive-", "/D_MSVC_TRADITIONAL=0", "-Wno-invalid-token-paste"}) {
		t.Fatalf("cl's options %s %q", msvc.Standard, msvc.Extra)
	}
	if len(msvc.Forced) != 1 || !strings.HasSuffix(msvc.Forced[0], "SharedPCH.UnrealEd.Cpp20.h") {
		t.Fatalf("the shared PCH's header is not forced in: %q", msvc.Forced)
	}
	if len(gnu.Extra) != 0 {
		t.Fatalf("cl's options away from Windows %q", gnu.Extra)
	}
}
