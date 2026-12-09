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

	"bmeditor-plantuml/bmext/host"
	"bmeditor-plantuml/internal/render"
)

func main() {
	s := host.New()
	r := render.New()
	s.Handle("render", func(ctx context.Context, raw json.RawMessage) (any, error) {
		var p struct {
			Text string `json:"text"`
			Path string `json:"path"`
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
		out, err := r.Render(ctx, render.Config{Server: c.Setting("server"), Java: c.Setting("java"), Jar: c.Setting("jar"), Dir: dir}, p.Text)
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
