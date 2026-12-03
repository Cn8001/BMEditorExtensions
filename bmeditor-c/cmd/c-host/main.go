// Command c-host is the C/C++ extension's backend. The editor starts it
// as the backend, and the frontend calls its methods with api.call; with
// the argument lsp it is the language server of C and C++ instead.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"bmeditor-c/bmext/host"
	"bmeditor-c/internal/loose"
	"bmeditor-c/internal/lsp"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "lsp" {
		if err := lsp.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "c-host lsp:", err)
			os.Exit(1)
		}
		return
	}
	s := host.New()
	runner := &runState{}
	s.Handle("workspace", func(_ context.Context, _ json.RawMessage) (any, error) {
		root, err := projectRoot(s)
		if err != nil {
			return nil, err
		}
		settings := s.Context().Project.Settings
		ws, err := loose.OpenWithSettings(root, settings)
		if err != nil {
			return nil, err
		}
		if len(settings) != 0 {
			if err := loose.Save(root, ws.Config); err != nil {
				return nil, &host.Error{Code: "INVALID_CONFIG", Message: err.Error()}
			}
		}
		return ws, nil
	})
	s.Handle("headers", func(_ context.Context, raw json.RawMessage) (any, error) {
		root, err := projectRoot(s)
		if err != nil {
			return nil, err
		}
		var p struct {
			File   string `json:"file"`
			Prefix string `json:"prefix"`
			Angled bool   `json:"angled"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &host.Error{Code: "BAD_PARAMS", Message: err.Error()}
		}
		cfg, err := loose.Load(root)
		if err != nil {
			return nil, err
		}
		cfg = loose.ApplySettings(cfg, s.Context().Project.Settings)
		return loose.Headers(root, cfg, p.File, p.Prefix, p.Angled), nil
	})
	s.Handle("build", func(ctx context.Context, _ json.RawMessage) (any, error) {
		root, cfg, err := projectConfig(s)
		if err != nil {
			return nil, err
		}
		return loose.Build(ctx, root, cfg)
	})
	s.Handle("run", func(ctx context.Context, _ json.RawMessage) (any, error) {
		root, cfg, err := projectConfig(s)
		if err != nil {
			return nil, err
		}
		runCtx, cancel := context.WithCancel(ctx)
		if !runner.start(cancel) {
			cancel()
			return nil, &host.Error{Code: "ALREADY_RUNNING", Message: "A C program is already running."}
		}
		defer runner.finish()
		result, err := loose.Run(runCtx, root, cfg)
		if err != nil {
			message := err.Error()
			if result.Build.Output != "" {
				message += "\n" + result.Build.Output
			}
			if result.Output != "" {
				message += "\n" + result.Output
			}
			return nil, &host.Error{Code: "RUN_FAILED", Message: message}
		}
		return result, nil
	})
	s.Handle("stop", func(_ context.Context, _ json.RawMessage) (any, error) {
		runner.stop()
		return nil, nil
	})
	host.Run(s)
}

type runState struct {
	mu     sync.Mutex
	cancel context.CancelFunc
}

func (r *runState) start(cancel context.CancelFunc) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.cancel != nil {
		return false
	}
	r.cancel = cancel
	return true
}

func (r *runState) finish() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancel = nil
}

func (r *runState) stop() {
	r.mu.Lock()
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func projectRoot(s *host.Server) (string, error) {
	ctx := s.Context()
	root := ctx.Folder
	if root == "" {
		root = ctx.Project.Dir
	}
	if root == "" {
		return "", &host.Error{Code: "NO_FOLDER", Message: "Open a C project folder first."}
	}
	return filepath.Abs(root)
}

func projectConfig(s *host.Server) (string, loose.Config, error) {
	root, err := projectRoot(s)
	if err != nil {
		return "", loose.Config{}, err
	}
	cfg, err := loose.Load(root)
	if err != nil {
		return "", loose.Config{}, err
	}
	return root, loose.ApplySettings(cfg, s.Context().Project.Settings), nil
}
