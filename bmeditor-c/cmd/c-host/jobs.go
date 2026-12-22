package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"bmeditor-c/bmext/host"
	"bmeditor-c/internal/build"
	"bmeditor-c/internal/debug"
	"bmeditor-c/internal/lldbdap"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
)

// A job is what Build, Rebuild, Clean, Configure and Run start: steps run
// one after another, the next only when the last succeeded. It answers at
// once; the frontend follows it with notifications:
//
//	c/started {what, target}
//	c/output  {stream, text}        each line, and each step's command
//	c/problem build.Problem         each error or warning, once
//	c/exit    {what, target, error} the end; error is "" on success
//	c/workspace                     the workspace, after a configure
type step struct {
	exec  model.Exec
	parse bool // read its output as problems (not a program's)
	// after runs when the step succeeds.
	after func()
}

type jobParams struct {
	Target string `json:"target"` // a Target.ID; "" for the workspace, or the startup project for run
}

func registerJobs(s *host.Server, st *state) {
	for _, verb := range []string{provider.VerbBuild, provider.VerbRebuild, provider.VerbClean, provider.VerbConfigure} {
		s.Handle(verb, handler(s, func(ctx context.Context, root string, p jobParams) (any, error) {
			steps, err := st.buildSteps(ctx, s, root, verb, p.Target)
			if err != nil {
				return nil, err
			}
			return nil, st.start(s, verb, p.Target, steps)
		}))
	}

	// run builds the startup project (or the target), then runs it: Visual
	// Studio's Start Without Debugging.
	s.Handle("run", handler(s, func(ctx context.Context, root string, p jobParams) (any, error) {
		target, err := st.target(ctx, s, root, p.Target)
		if err != nil {
			return nil, err
		}
		steps, err := st.buildSteps(ctx, s, root, provider.VerbBuild, buildTarget(st, target))
		if err != nil {
			return nil, err
		}
		steps = append(steps, step{exec: model.Exec{Program: target.Artifact, Args: target.Args, Dir: target.Dir}})
		return nil, st.start(s, "run", target.ID, steps)
	}))

	s.Handle("stop", func(context.Context, json.RawMessage) (any, error) {
		st.runner.Stop()
		return nil, nil
	})

	s.Handle("status", func(context.Context, json.RawMessage) (any, error) {
		return map[string]string{"running": st.runner.Running()}, nil
	})

	// debugLaunch is the launch of the startup project (or the target), for
	// api.debug.start; the frontend builds first.
	s.Handle("debugLaunch", handler(s, func(ctx context.Context, root string, p struct {
		Target  string `json:"target"`
		Adapter string `json:"adapter"`
	}) (any, error) {
		target, err := st.target(ctx, s, root, p.Target)
		if err != nil {
			return nil, err
		}
		l, err := debug.For(target, p.Adapter)
		if errors.Is(err, debug.ErrNoDebugger) {
			return nil, &host.Error{Code: "NO_DEBUGGER", Message: err.Error()}
		}
		if err != nil {
			return nil, &host.Error{Code: "CANNOT_DEBUG", Message: err.Error()}
		}
		if l.Adapter == "lldb" {
			l.Args[lldbdap.WorkspaceArg] = root // whose settings it takes
		}
		return l, nil
	}))
}

// buildTarget is what to build for a run: the target, unless the provider
// builds only whole workspaces (a loose folder).
func buildTarget(st *state, t model.Target) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ws != nil && st.ws.System == "loose" {
		return ""
	}
	return t.ID
}

// target is the target of that id, else the startup project; it must be a
// program.
func (st *state) target(ctx context.Context, s *host.Server, root, id string) (model.Target, error) {
	ws, _, _, err := st.current(ctx, s, root)
	if err != nil {
		return model.Target{}, err
	}
	if id == "" {
		id = ws.Startup
	}
	for _, t := range ws.Targets {
		if t.ID == id {
			if !t.Runnable {
				return t, &host.Error{Code: "NOT_RUNNABLE", Message: t.Name + " is a library, not a program. Pick a startup project in the Solution Explorer."}
			}
			return t, nil
		}
	}
	if id == "" {
		return model.Target{}, &host.Error{Code: "NO_STARTUP", Message: "No program to run here. Pick a startup project in the Solution Explorer."}
	}
	return model.Target{}, &host.Error{Code: "NO_TARGET", Message: "No target " + id + " in this workspace."}
}

// buildSteps are a verb's steps: a CMake project not configured yet is
// configured first, as Visual Studio does.
func (st *state) buildSteps(ctx context.Context, s *host.Server, root, verb, target string) ([]step, error) {
	ws, p, set, err := st.current(ctx, s, root)
	if err != nil {
		return nil, err
	}
	o := provider.Options{Settings: set}
	var steps []step
	reload := func() {
		if _, err := st.open(context.Background(), s, root); err == nil {
			_ = s.Notify("c/workspace", st.answer(true, ""))
		}
	}
	if ws.State == "unconfigured" && verb != provider.VerbConfigure {
		e, err := p.Build(ws, o, provider.VerbConfigure, "")
		if err != nil {
			return nil, refusal(err)
		}
		steps = append(steps, step{exec: e, parse: true, after: reload})
		if verb == provider.VerbClean {
			return steps, nil
		}
	}
	e, err := p.Build(ws, o, verb, target)
	if err != nil {
		return nil, refusal(err)
	}
	next := step{exec: e, parse: true}
	if verb == provider.VerbConfigure {
		next.after = reload
	}
	return append(steps, next), nil
}

func refusal(err error) error {
	if errors.Is(err, provider.ErrUnsupported) {
		return &host.Error{Code: "UNSUPPORTED", Message: err.Error()}
	}
	return &host.Error{Code: "BUILD_FAILED", Message: err.Error()}
}

// start runs the steps in order and tells the frontend as they go.
func (st *state) start(s *host.Server, what, target string, steps []step) error {
	info := map[string]string{"what": what, "target": target}
	end := func(err error) {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		_ = s.Notify("c/exit", map[string]string{"what": what, "target": target, "error": msg})
	}
	var run func(i int) error
	run = func(i int) error {
		sp := steps[i]
		_ = s.Notify("c/output", build.Line{Stream: "info", Text: "> " + commandLine(sp.exec)})
		parser := build.NewParser(sp.exec.Dir, sp.exec.Parser)
		line := func(l build.Line) {
			_ = s.Notify("c/output", l)
			if !sp.parse {
				return
			}
			for _, pr := range parser.Line(l.Text) {
				_ = s.Notify("c/problem", pr)
			}
		}
		done := func(err error) {
			if sp.parse {
				for _, pr := range parser.Flush() {
					_ = s.Notify("c/problem", pr)
				}
			}
			if err != nil {
				end(err)
				return
			}
			if sp.after != nil {
				sp.after()
			}
			if i+1 == len(steps) {
				end(nil)
				return
			}
			if err := run(i + 1); err != nil {
				end(err)
			}
		}
		return st.runner.Start(sp.exec, what, line, done)
	}
	if running := st.runner.Running(); running != "" {
		return &host.Error{Code: "RUNNING", Message: "Something is running already (" + running + "); stop it first."}
	}
	// Started goes first, so the frontend has cleared its output before the
	// first line; a step that cannot start ends the job like a failed one.
	_ = s.Notify("c/started", info)
	if err := run(0); err != nil {
		end(err)
	}
	return nil
}

// commandLine is a command as a shell would show it.
func commandLine(e model.Exec) string {
	parts := []string{quote(e.Program)}
	for _, a := range e.Args {
		parts = append(parts, quote(a))
	}
	return strings.Join(parts, " ")
}

func quote(s string) string {
	if s != "" && !strings.ContainsAny(s, " \t\"'") {
		return s
	}
	return fmt.Sprintf("%q", s)
}
