// Command plantuml-host is the PlantUML extension's backend: it draws a
// file's diagrams as SVG, through the PlantUML it runs from plantuml.jar or
// through the PlantUML server named in Settings.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"bmeditor-plantuml/bmext/host"
	"bmeditor-plantuml/internal/render"
)

func main() {
	s := host.New()
	r := render.New()
	// The last drawing shared, for the PlantUML window, which has no text of
	// the main window's tabs: the main window draws, and each drawing it
	// shares reaches the window as a drawing notification.
	var mu sync.Mutex
	var last *drawing
	share := func(d drawing) {
		mu.Lock()
		last = &d
		mu.Unlock()
		_ = s.Notify("drawing", d)
	}
	s.Handle("last", func(context.Context, json.RawMessage) (any, error) {
		mu.Lock()
		defer mu.Unlock()
		return last, nil
	})
	s.Handle("render", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			Text  string `json:"text"`
			Path  string `json:"path"`
			Name  string `json:"name"`
			Share bool   `json:"share"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, &host.Error{Code: "BAD_PARAMS", Message: err.Error()}
		}
		c := s.Context()
		dir := c.Folder
		if dir == "" {
			dir = c.Project.Dir
		}
		if dir == "" && p.Path != "" {
			dir = filepath.Dir(p.Path)
		}
		out, err := r.Render(ctx, render.Config{With: c.Setting("drawWith"), Server: c.Setting("server"), Jar: c.Setting("jar"), Dir: dir}, p.Text)
		if p.Share && ctx.Err() == nil {
			d := drawing{Path: p.Path, Name: p.Name, Diagrams: out}
			if err != nil {
				d.Failure = err.Error()
				mu.Lock()
				if last != nil && last.Path == p.Path {
					d.Diagrams = last.Diagrams // the last good drawing stays, under what went wrong
				}
				mu.Unlock()
			}
			if d.Diagrams == nil {
				d.Diagrams = []render.Diagram{}
			}
			share(d)
		}
		if errors.Is(err, render.ErrNoPlantUML) {
			return nil, &host.Error{Code: "NO_PLANTUML", Message: err.Error()}
		}
		if err != nil {
			return nil, &host.Error{Code: "PLANTUML", Message: err.Error()}
		}
		return out, nil
	})
	err := s.Serve(context.Background(), os.Stdin, os.Stdout)
	r.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// drawing is what the PlantUML window shows, as the frontend's Drawing.
type drawing struct {
	Path     string           `json:"path"`
	Name     string           `json:"name"`
	Diagrams []render.Diagram `json:"diagrams"`
	Failure  string           `json:"failure"`
	Busy     bool             `json:"busy"`
}
