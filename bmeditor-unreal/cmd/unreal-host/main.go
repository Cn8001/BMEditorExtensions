// Command unreal-host is the Unreal extension's backend. Building, running
// and debugging the project's C++ are the C/C++ extension's: this one
// writes the settings that takes, and does what is Unreal's own.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"bmeditor-unreal/bmext/host"
	"bmeditor-unreal/internal/job"
	"bmeditor-unreal/internal/ue"
)

func main() {
	s := host.New()
	register(s, &state{})
	host.Run(s)
}

type state struct {
	runner job.Runner

	mu     sync.Mutex
	follow bool
}

func root(s *host.Server) string {
	c := s.Context()
	if c.Folder != "" {
		return c.Folder
	}
	return c.Project.Dir
}

func open(s *host.Server) (*ue.Project, error) {
	r := root(s)
	if r == "" {
		return nil, nil
	}
	return ue.Open(r, strings.TrimSpace(s.Context().Setting("enginePath")))
}

// handler wraps a method that needs the open project.
func handler[T any](s *host.Server, fn func(p *ue.Project, v T) (any, error)) host.Handler {
	return func(_ context.Context, raw json.RawMessage) (any, error) {
		p, err := open(s)
		if err != nil {
			return nil, err
		}
		if p == nil {
			return nil, &host.Error{Code: "NO_PROJECT", Message: "No .uproject or .uplugin in the open folder."}
		}
		var v T
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &v); err != nil {
				return nil, &host.Error{Code: "BAD_PARAMS", Message: err.Error()}
			}
		}
		return fn(p, v)
	}
}

type none struct{}

func needEngine(p *ue.Project) error {
	if p.Engine == "" {
		return &host.Error{Code: "NO_ENGINE", Message: "The engine of " + p.Name + " was not found (" + p.Association + "). Set its folder in Settings › Unreal Engine."}
	}
	return nil
}

func register(s *host.Server, st *state) {
	// project is the open folder's, null when it is not Unreal's.
	s.Handle("project", func(context.Context, json.RawMessage) (any, error) {
		p, err := open(s)
		if err != nil || p == nil {
			return nil, err
		}
		return struct {
			*ue.Project
			Platform  string `json:"platform"`
			Generated bool   `json:"generated"` // what the C/C++ extension opens is there
			Untouched bool   `json:"untouched"` // and its settings are not
		}{p, ue.Platform(), exists(p.Generated()), p.Ready() == nil && p.Untouched()}, nil
	})

	// setup writes the C/C++ extension's settings, and answers what changed.
	s.Handle("setup", handler(s, func(p *ue.Project, _ none) (any, error) {
		changed, err := p.Setup()
		if err != nil {
			return nil, &host.Error{Code: "SETUP", Message: err.Error()}
		}
		return changed, nil
	}))
	s.Handle("generate", handler(s, func(p *ue.Project, _ none) (any, error) {
		if err := p.Ready(); err != nil {
			return nil, &host.Error{Code: "GENERATE", Message: err.Error()}
		}
		if err := p.Prepare(); err != nil {
			return nil, &host.Error{Code: "GENERATE", Message: err.Error()}
		}
		return nil, st.start(s, "generate", p.Generate())
	}))
	s.Handle("package", handler(s, func(p *ue.Project, o ue.PackageOptions) (any, error) {
		if err := needEngine(p); err != nil {
			return nil, err
		}
		if p.Plugin != "" {
			return nil, &host.Error{Code: "PACKAGE", Message: "A plugin is packaged in a project that uses it."}
		}
		return nil, st.start(s, "package", p.Package(o))
	}))
	s.Handle("package.reveal", handler(s, func(p *ue.Project, o ue.PackageOptions) (any, error) {
		if err := ue.Reveal(p.OutputDir(o)); err != nil {
			return nil, &host.Error{Code: "NO_PACKAGE", Message: "Nothing is packaged there yet: " + p.OutputDir(o)}
		}
		return nil, nil
	}))
	s.Handle("stop", func(context.Context, json.RawMessage) (any, error) {
		st.runner.Stop()
		return nil, nil
	})

	// launch opens the project in the Unreal Editor, or plays it alone.
	s.Handle("launch", handler(s, func(p *ue.Project, v struct{ Game bool }) (any, error) {
		if err := needEngine(p); err != nil {
			return nil, err
		}
		if err := p.Prepare(); err != nil {
			return nil, &host.Error{Code: "LAUNCH", Message: err.Error()}
		}
		args := []string{p.File}
		if v.Game {
			args = append(args, "-game", "-log", "-windowed", "-ResX=1280", "-ResY=720")
		}
		args = append(args, ue.Split(s.Context().Setting("editorArgs"))...)
		if err := ue.Detach(p.EditorProgram(), args...); err != nil {
			return nil, &host.Error{Code: "LAUNCH", Message: err.Error()}
		}
		return nil, nil
	}))

	s.Handle("processes", handler(s, func(p *ue.Project, _ none) (any, error) { return p.Processes() }))
	s.Handle("attach", handler(s, func(p *ue.Project, v ue.Process) (any, error) {
		return map[string]any{"launch": p.Attach(v.PID, v.Path, s.Context().Setting("debugger")), "help": ue.AttachHelp()}, nil
	}))

	s.Handle("class.kinds", func(context.Context, json.RawMessage) (any, error) { return ue.Kinds, nil })
	s.Handle("class.new", handler(s, func(p *ue.Project, v struct{ Kind, Name, Module, Folder string }) (any, error) {
		header, source, err := p.NewClass(v.Kind, strings.TrimSpace(v.Name), v.Module, v.Folder)
		if err != nil {
			return nil, &host.Error{Code: "NEW_CLASS", Message: err.Error()}
		}
		return map[string]string{"header": header, "source": source}, nil
	}))

	s.Handle("log.follow", handler(s, func(p *ue.Project, _ none) (any, error) {
		st.mu.Lock()
		start := !st.follow
		st.follow = true
		st.mu.Unlock()
		if start {
			go follow(s)
		}
		return ue.LogPath(p.File), nil
	}))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// start runs a job. It answers at once; the frontend follows it with
// notifications:
//
//	unreal/started {what}
//	unreal/output  {stream, text}
//	unreal/problem ue.Problem
//	unreal/exit    {what, error}   error is "" on success
func (st *state) start(s *host.Server, what string, c ue.Command) error {
	line := func(l job.Line) {
		_ = s.Notify("unreal/output", l)
		if p, ok := ue.ParseProblem(l.Text); ok {
			_ = s.Notify("unreal/problem", p)
		}
	}
	// The job's first lines wait until the frontend heard that it started.
	ready := make(chan struct{})
	err := st.runner.Start(c.Program, c.Dir, what, c.Args,
		func(l job.Line) { <-ready; line(l) },
		func(err error) {
			<-ready
			msg := ""
			if err != nil {
				msg = err.Error()
			}
			_ = s.Notify("unreal/exit", map[string]string{"what": what, "error": msg})
		})
	if errors.Is(err, job.ErrRunning) {
		return &host.Error{Code: "RUNNING", Message: "Something is running already (" + st.runner.Running() + "); stop it first."}
	}
	if err != nil {
		return &host.Error{Code: "START", Message: err.Error()}
	}
	_ = s.Notify("unreal/started", map[string]string{"what": what})
	_ = s.Notify("unreal/output", job.Line{Stream: "info", Text: "> " + filepath.Base(c.Program) + " " + strings.Join(c.Args, " ")})
	close(ready)
	return nil
}

// follow tells the window what the log of the open project gets
// (unreal/log), starting over with another project's.
func follow(s *host.Server) {
	var l *ue.Log
	for ; ; time.Sleep(500 * time.Millisecond) {
		r := root(s)
		if r == "" {
			continue
		}
		file := ue.File(r)
		if file == "" {
			continue
		}
		if path := ue.LogPath(file); l == nil || l.Path != path {
			l = &ue.Log{Path: path}
		}
		for {
			lines, fresh, err := l.Poll()
			if err != nil || !fresh && len(lines) == 0 {
				break
			}
			_ = s.Notify("unreal/log", map[string]any{"lines": lines, "fresh": fresh})
		}
	}
}
