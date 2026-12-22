// Command c-host is the C/C++ extension's backend. The editor starts it as
// the backend, and the frontend calls its methods with api.call; with the
// argument lsp it is the language server of C and C++ instead, and with gdb
// or lldb the debug adapter of that debugger (internal/gdbdap, lldbdap).
//
// The backend opens the folder with the project system that fits it
// (internal/providers): the Solution Explorer's tree, the configurations,
// the targets. It writes the compilation database clangd reads, and runs
// builds and programs, one at a time, telling the frontend as they go.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"bmeditor-c/bmext/host"
	"bmeditor-c/internal/build"
	"bmeditor-c/internal/gdbdap"
	"bmeditor-c/internal/lldbdap"
	"bmeditor-c/internal/loose"
	"bmeditor-c/internal/lsp"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/providers"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "lsp" {
		if err := lsp.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "c-host lsp:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "gdb" {
		if err := gdbdap.Run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "c-host gdb:", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "lldb" {
		if err := lldbdap.Run(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "c-host lldb:", err)
			os.Exit(1)
		}
		return
	}
	data, err := settings.Data()
	if err != nil {
		fmt.Fprintln(os.Stderr, "c-host:", err)
		os.Exit(1)
	}
	s := host.New()
	register(s, &state{data: data})
	host.Run(s)
}

// state is what the backend keeps between calls: the open workspace.
type state struct {
	data string // the extension's data folder

	mu       sync.Mutex
	root     string
	ws       *model.Workspace
	p        provider.Provider
	s        settings.Settings
	debugger *string // found once

	runner build.Runner
}

// root is the folder the extension works in: the open folder, else the
// project's.
func root(s *host.Server) (string, error) {
	c := s.Context()
	r := c.Folder
	if r == "" {
		r = c.Project.Dir
	}
	if r == "" {
		return "", &host.Error{Code: "NO_FOLDER", Message: "Open a folder of C or C++ code first."}
	}
	return filepath.Abs(r)
}

func params[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &v); err != nil {
			return v, &host.Error{Code: "BAD_PARAMS", Message: err.Error()}
		}
	}
	return v, nil
}

// handler wraps a method that needs the open folder.
func handler[T any](s *host.Server, fn func(ctx context.Context, root string, p T) (any, error)) host.Handler {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		r, err := root(s)
		if err != nil {
			return nil, err
		}
		p, err := params[T](raw)
		if err != nil {
			return nil, err
		}
		return fn(ctx, r, p)
	}
}

type none struct{}

// settingsFor are the editor's settings, the project's over the global
// ones, with the user's picks in the Solution Explorer over both.
func (st *state) settingsFor(s *host.Server, root string) settings.Settings {
	c := s.Context()
	values := map[string]string{}
	maps.Copy(values, c.Settings)
	for k, v := range c.Project.Settings {
		if v != "" {
			values[k] = v
		}
	}
	out := settings.From(values)
	loadPicks(st.data, root).apply(&out)
	return out
}

// open reads the folder again, writes its database, and saves the settings
// for the language server. It answers what the frontend shows.
func (st *state) open(ctx context.Context, s *host.Server, root string) (any, error) {
	set := st.settingsFor(s, root)
	ws, p, err := providers.Open(ctx, root, set)
	if errors.Is(err, providers.ErrNoProject) {
		return nil, &host.Error{Code: "NO_PROJECT", Message: "No C or C++ project or sources in " + filepath.Base(root) + "."}
	}
	if err != nil {
		return nil, &host.Error{Code: "LOAD_FAILED", Message: err.Error()}
	}
	if err := settings.Save(st.data, root, set); err != nil {
		return nil, err
	}
	changed := false
	var problem string
	if _, c, err := providers.Regenerate(ctx, p, ws, set, st.data); err != nil {
		problem = "The compilation database was not written: " + err.Error()
	} else {
		changed = c
	}
	st.mu.Lock()
	st.root, st.ws, st.p, st.s = root, ws, p, set
	st.mu.Unlock()
	return st.answer(changed, problem), nil
}

// workspaceAnswer is the frontend's view of the workspace.
type workspaceAnswer struct {
	Workspace *model.Workspace `json:"workspace"`
	// Changed says the database changed: clangd should start again.
	Changed  bool   `json:"changed"`
	Clangd   string `json:"clangd"`   // its path, "" when not found
	Debugger string `json:"debugger"` // the manifest's debugger id, "" with none
	Problem  string `json:"problem,omitempty"`
}

func (st *state) answer(changed bool, problem string) workspaceAnswer {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.debugger == nil {
		d := toolchain.Debugger()
		st.debugger = &d
	}
	return workspaceAnswer{Workspace: st.ws, Changed: changed, Clangd: toolchain.Clangd(st.s.ClangdPath), Debugger: *st.debugger, Problem: problem}
}

// current is the open workspace of root, read when it is not open yet.
func (st *state) current(ctx context.Context, s *host.Server, root string) (*model.Workspace, provider.Provider, settings.Settings, error) {
	st.mu.Lock()
	ws, p, set, open := st.ws, st.p, st.s, st.root
	st.mu.Unlock()
	if ws != nil && open == root {
		return ws, p, set, nil
	}
	if _, err := st.open(ctx, s, root); err != nil {
		return nil, nil, set, err
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.ws, st.p, st.s, nil
}

func register(s *host.Server, st *state) {
	s.Handle("workspace", handler(s, func(ctx context.Context, root string, _ none) (any, error) {
		return st.open(ctx, s, root)
	}))

	// view is the workspace as it is open, for the Solution Explorer in a
	// window of its own (frontend/remote.ts), and the job that runs. The two
	// ui methods are what that window and the main one say to each other.
	s.Handle("view", handler(s, func(ctx context.Context, root string, _ none) (any, error) {
		if _, _, _, err := st.current(ctx, s, root); err != nil {
			return nil, err
		}
		return struct {
			workspaceAnswer
			Job string `json:"job"`
		}{st.answer(false, ""), st.runner.Running()}, nil
	}))
	s.Handle("ui.do", func(_ context.Context, raw json.RawMessage) (any, error) { return nil, s.Notify("c/do", raw) })
	s.Handle("ui.tell", func(_ context.Context, raw json.RawMessage) (any, error) { return nil, s.Notify("c/view", raw) })

	// setConfiguration picks the configuration (a preset, for CMake) and
	// platform, as Visual Studio's drop-downs do.
	s.Handle("setConfiguration", handler(s, func(ctx context.Context, root string, p struct {
		Configuration string `json:"configuration"`
		Platform      string `json:"platform"`
	}) (any, error) {
		picks := loadPicks(st.data, root)
		picks.Configuration, picks.Platform = p.Configuration, p.Platform
		if err := picks.save(st.data, root); err != nil {
			return nil, err
		}
		return st.open(ctx, s, root)
	}))

	s.Handle("setStartup", handler(s, func(ctx context.Context, root string, p struct {
		Target string `json:"target"`
	}) (any, error) {
		picks := loadPicks(st.data, root)
		picks.Startup = p.Target
		if err := picks.save(st.data, root); err != nil {
			return nil, err
		}
		return st.open(ctx, s, root)
	}))

	// projectItems are the files of a project read only when it is opened
	// in the Solution Explorer (Unreal Engine's own).
	s.Handle("projectItems", handler(s, func(ctx context.Context, root string, p struct {
		Path string `json:"path"`
	}) (any, error) {
		ws, prov, _, err := st.current(ctx, s, root)
		if err != nil {
			return nil, err
		}
		d, ok := prov.(provider.Deferring)
		if !ok {
			return nil, fmt.Errorf("%s reads every project when it opens", prov.ID())
		}
		items, err := d.Items(ctx, ws, p.Path)
		if err != nil {
			return nil, err
		}
		return map[string]any{"items": items}, nil
	}))

	// headers are the #include names to offer when clangd is missing.
	s.Handle("headers", handler(s, func(_ context.Context, root string, p struct {
		File   string `json:"file"`
		Prefix string `json:"prefix"`
		Angled bool   `json:"angled"`
	}) (any, error) {
		cfg, err := loose.Load(root)
		if err != nil {
			cfg = loose.Defaults()
		}
		cfg = loose.ApplySettings(cfg, st.settingsFor(s, root).Raw)
		return loose.Headers(root, cfg, p.File, p.Prefix, p.Angled), nil
	}))

	registerJobs(s, st)
	registerTools(s, st)
	registerFiles(s, st)
}
