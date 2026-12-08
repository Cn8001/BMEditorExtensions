// Package compdbproj opens a folder whose build system already wrote a
// compile_commands.json at its root (UnrealBuildTool's
// -mode=GenerateClangDatabase, Bear, Meson, a CMake symlink): the database
// says how each file compiles, and is taken as it is.
package compdbproj

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
)

// Provider is a folder with its own compilation database.
type Provider struct{}

func (Provider) ID() string { return "compdb" }

// Detect fits a folder with compile_commands.json at its root: over a
// plain folder of sources, whose bare commands know none of the project's
// include folders or defines, and under a build system the extension
// reads itself.
func (Provider) Detect(root string) int {
	if _, err := os.Stat(filepath.Join(root, compdb.Name)); err == nil {
		return 20
	}
	return 0
}

func (Provider) Load(_ context.Context, root string, _ provider.Options) (*model.Workspace, error) {
	path := filepath.Join(root, compdb.Name)
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("no %s in %s", compdb.Name, root)
	}
	name := filepath.Base(filepath.Clean(root))
	ws := &model.Workspace{System: "compdb", Root: root, Name: name, State: "ready"}
	project := &model.Item{Kind: model.KindProject, Name: name, Path: root, Children: model.FileTree(root, model.Sources(root, 20000))}
	ws.Solution = &model.Solution{Name: name, Items: []*model.Item{project, {Kind: model.KindFile, Name: compdb.Name, Path: path}}}
	return ws, nil
}

// Commands are the database's, read again each time so a regenerated one
// is picked up.
func (Provider) Commands(_ context.Context, ws *model.Workspace, _ provider.Options) ([]model.Command, error) {
	return compdb.Read(filepath.Join(ws.Root, compdb.Name))
}

// Build is the build system's own: the database does not say how to run it.
func (Provider) Build(_ *model.Workspace, _ provider.Options, verb, _ string) (model.Exec, error) {
	return model.Exec{}, fmt.Errorf("%w: %s from a compile_commands.json alone", provider.ErrUnsupported, verb)
}
