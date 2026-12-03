package provider

import (
	"context"
	"testing"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/settings"
)

type fake struct {
	id    string
	score int
}

func (f fake) ID() string                                                      { return f.id }
func (f fake) Detect(string) int                                               { return f.score }
func (f fake) Load(context.Context, string, Options) (*model.Workspace, error) { return nil, nil }
func (f fake) Commands(context.Context, *model.Workspace, Options) ([]model.Command, error) {
	return nil, nil
}
func (f fake) Build(*model.Workspace, Options, string, string) (model.Exec, error) {
	return model.Exec{}, nil
}

func TestPick_TheBestFitUnlessTheSettingsNameOne(t *testing.T) {
	// Arrange
	all := []Provider{fake{"msbuild", 0}, fake{"cmake", 20}, fake{"loose", 10}}

	// Act
	auto := Pick("/w", settings.Defaults(), all)
	named := Pick("/w", settings.Settings{System: "loose"}, all)
	none := Pick("/w", settings.Defaults(), []Provider{fake{"msbuild", 0}})

	// Assert
	if auto.ID() != "cmake" || named.ID() != "loose" || none != nil {
		t.Fatalf("auto %v, named %v, none %v", auto, named, none)
	}
}

func TestActive_TheNamedConfigurationElseDebug(t *testing.T) {
	list := []model.Configuration{{Name: "Release", Platform: "Win32"}, {Name: "Debug", Platform: "x64"}, {Name: "Release", Platform: "x64"}}
	if got := Active(list, settings.Settings{Configuration: "release", Platform: "X64"}); got != list[2] {
		t.Fatalf("named %+v", got)
	}
	if got := Active(list, settings.Settings{}); got != list[1] {
		t.Fatalf("default %+v", got)
	}
	if got := Active(nil, settings.Settings{}); got != (model.Configuration{}) {
		t.Fatalf("none %+v", got)
	}
}

func TestStartup_TheNamedTargetElseTheFirstThatRuns(t *testing.T) {
	targets := []model.Target{{ID: "core", Name: "Core"}, {ID: "game", Name: "Game", Runnable: true}, {ID: "tool", Name: "Tool", Runnable: true}}
	if got := Startup(targets, settings.Settings{Startup: "Tool"}); got != "tool" {
		t.Fatalf("named %q", got)
	}
	if got := Startup(targets, settings.Settings{}); got != "game" {
		t.Fatalf("default %q", got)
	}
}
