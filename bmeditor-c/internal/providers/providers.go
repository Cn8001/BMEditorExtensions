// Package providers lists the project systems and opens a folder with the
// one that fits. A new system (Unreal) is one more entry in All.
package providers

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"bmeditor-c/internal/cmake"
	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/compdbproj"
	"bmeditor-c/internal/loose"
	"bmeditor-c/internal/makeproj"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/msbuild"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

// All are the providers, strongest first where two score the same.
var All = []provider.Provider{msbuild.Provider{}, cmake.Provider{}, makeproj.Provider{}, compdbproj.Provider{}, loose.Provider{}}

// ErrNoProject is a folder no provider fits.
var ErrNoProject = errors.New("no C or C++ project in this folder")

// Open reads root with the provider the settings name, or the one that
// fits best.
func Open(ctx context.Context, root string, s settings.Settings) (*model.Workspace, provider.Provider, error) {
	p := provider.Pick(root, s, All)
	if p == nil {
		if s.System != "" && s.System != "auto" {
			return nil, nil, fmt.Errorf("%w: no project system %q", ErrNoProject, s.System)
		}
		return nil, nil, ErrNoProject
	}
	ws, err := p.Load(ctx, root, provider.Options{Settings: s})
	if err != nil {
		return nil, p, err
	}
	return ws, p, nil
}

// Regenerate writes the workspace's compilation database to the folder
// clangd reads it from (settings.Folder), with its compilers beside it
// (compdb.DriversName), and says whether either changed: clangd takes new
// compilers only when it starts again.
func Regenerate(ctx context.Context, p provider.Provider, ws *model.Workspace, s settings.Settings, data string) (string, bool, error) {
	cmds, err := p.Commands(ctx, ws, provider.Options{Settings: s})
	if err != nil {
		return "", false, err
	}
	dir := settings.Folder(data, ws.Root)
	// The compilers first: Write factors long commands into response files.
	drivers := compdb.Drivers(cmds, exec.LookPath)
	changed, err := compdb.Write(dir, cmds)
	if err != nil {
		return dir, changed, err
	}
	again, err := compdb.WriteDrivers(dir, drivers)
	return dir, changed || again, err
}
