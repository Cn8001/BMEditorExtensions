package msbuild

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"bmeditor-c/internal/model"
)

// Unreal Engine's generated solutions put the engine in as one project
// (UE5, in the Engine folder) of every engine source: tens of thousands of
// files, each with hundreds of include folders. Read like the game's, it
// took seconds to load, sent the Solution Explorer megabytes, and gave
// clangd a database of gigabytes to index, so it never answered. The
// engine's files are reached from the game's (its include folders name
// them all), so the engine project is left out of the database and its
// files are read only when the Solution Explorer opens it.

// unreal is whether the solution is Unreal's: a .uproject beside it.
func unreal(s *Solution) bool {
	found, _ := filepath.Glob(filepath.Join(filepath.Dir(s.Path), "*.uproject"))
	return len(found) > 0
}

// engine is whether an entry of an Unreal solution is the engine's.
func engine(s *Solution, e *Entry) bool {
	switch strings.ToUpper(e.Name) {
	case "UE4", "UE5":
		return true
	}
	for _, f := range s.Entries {
		if f.Folder && f.GUID == e.Parent && strings.EqualFold(f.Name, "Engine") {
			return true
		}
	}
	return false
}

// deferred is an engine project, read when it is opened.
type deferred struct {
	path, configuration, solution string
	project                       *Project
}

// Items are a deferred project's files, as the Solution Explorer shows
// them.
func (Provider) Items(_ context.Context, ws *model.Workspace, path string) ([]*model.Item, error) {
	cache, _ := ws.Cache.(*loaded)
	if cache == nil {
		return nil, fmt.Errorf("the solution is not loaded")
	}
	cache.mu.Lock()
	defer cache.mu.Unlock()
	d := cache.deferred[strings.ToLower(path)]
	if d == nil {
		return nil, fmt.Errorf("%s is not a project of the solution read when opened", filepath.Base(path))
	}
	if d.project == nil {
		p, err := LoadProject(d.path, Global{Configuration: d.configuration, SolutionPath: d.solution})
		if err != nil {
			return nil, err
		}
		d.project = p
	}
	return files(d.project), nil
}
