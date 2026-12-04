// Package provider is the one seam between the extension and a project
// system. A provider reads a folder into the model (internal/model), tells
// what compiles each file, and how to build. The msbuild, cmake and loose
// packages are providers; an Unreal one is meant to be one more, added to
// All in internal/providers, with nothing else to change.
package provider

import (
	"context"
	"errors"
	"sort"
	"strings"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/settings"
)

// Verbs of Build.
const (
	VerbBuild     = "build"
	VerbRebuild   = "rebuild"
	VerbClean     = "clean"
	VerbConfigure = "configure" // CMake's configure; others have none
)

// ErrUnsupported is a verb a provider cannot do, on this system or at all.
var ErrUnsupported = errors.New("not supported")

// Options are what a provider is opened with.
type Options struct {
	Settings settings.Settings
}

// Provider is a project system.
type Provider interface {
	// ID names it in settings ("system") and in the model.
	ID() string
	// Detect scores how well it fits the folder: 0 when not at all. A
	// stronger signal (a solution of C++ projects) scores higher than a
	// weaker one (C sources in the folder).
	Detect(root string) int
	// Load reads the folder in the configuration the settings name, or the
	// first one.
	Load(ctx context.Context, root string, o Options) (*model.Workspace, error)
	// Commands are the compilation database for the workspace's active
	// configuration.
	Commands(ctx context.Context, ws *model.Workspace, o Options) ([]model.Command, error)
	// Build is how to build, rebuild, clean or configure, the whole
	// workspace or one target (by Target.ID).
	Build(ws *model.Workspace, o Options, verb, target string) (model.Exec, error)
}

// Deferring is a provider with projects whose files are read only when
// the Solution Explorer opens them (model.Item.Deferred).
type Deferring interface {
	// Items are the files of the deferred project at path.
	Items(ctx context.Context, ws *model.Workspace, path string) ([]*model.Item, error)
}

// Pick is the provider for root: the one the settings name, else the one
// that fits best. Ties go to the earlier in all.
func Pick(root string, s settings.Settings, all []Provider) Provider {
	if s.System != "" && s.System != "auto" {
		for _, p := range all {
			if p.ID() == s.System {
				return p
			}
		}
	}
	type scored struct {
		p     Provider
		score int
	}
	var list []scored
	for _, p := range all {
		if n := p.Detect(root); n > 0 {
			list = append(list, scored{p, n})
		}
	}
	if len(list) == 0 {
		return nil
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].score > list[j].score })
	return list[0].p
}

// Active picks a configuration from the list: the one the settings name,
// else Debug for the first platform, else the first.
func Active(list []model.Configuration, s settings.Settings) model.Configuration {
	for _, c := range list {
		if strings.EqualFold(c.Name, s.Configuration) && (s.Platform == "" || strings.EqualFold(c.Platform, s.Platform)) {
			return c
		}
	}
	for _, c := range list {
		if strings.EqualFold(c.Name, "Debug") {
			return c
		}
	}
	if len(list) > 0 {
		return list[0]
	}
	return model.Configuration{}
}

// Startup is the target to run: the one the settings name, else the
// first that runs.
func Startup(targets []model.Target, s settings.Settings) string {
	for _, t := range targets {
		if t.ID == s.Startup || t.Name == s.Startup {
			return t.ID
		}
	}
	for _, t := range targets {
		if t.Runnable {
			return t.ID
		}
	}
	return ""
}
