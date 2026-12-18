package main

import (
	"context"

	"bmeditor-c/bmext/host"
	"bmeditor-c/internal/fileops"
)

// registerFiles adds the Solution Explorer's New, Rename, Delete and
// Move. Each answers the workspace read again (answer), and the files
// that moved.
func registerFiles(s *host.Server, st *state) {
	ops := func(ctx context.Context, root string) (fileops.Ops, error) {
		ws, _, _, err := st.current(ctx, s, root)
		return fileops.Ops{WS: ws}, err
	}
	after := func(ctx context.Context, root string, out map[string]any, err error) (any, error) {
		ws, openErr := st.open(ctx, s, root)
		if err != nil {
			return nil, err
		}
		if openErr != nil {
			return nil, openErr
		}
		out["answer"] = ws
		return out, nil
	}

	s.Handle("newFile", handler(s, func(ctx context.Context, root string, p struct {
		Parent fileops.Node `json:"parent"`
		Name   string       `json:"name"`
	}) (any, error) {
		o, err := ops(ctx, root)
		if err != nil {
			return nil, err
		}
		path, err := o.NewFile(p.Parent, p.Name)
		return after(ctx, root, map[string]any{"path": path}, err)
	}))

	s.Handle("newFolder", handler(s, func(ctx context.Context, root string, p struct {
		Parent fileops.Node `json:"parent"`
		Name   string       `json:"name"`
	}) (any, error) {
		o, err := ops(ctx, root)
		if err != nil {
			return nil, err
		}
		return after(ctx, root, map[string]any{}, o.NewFolder(p.Parent, p.Name))
	}))

	s.Handle("renameNode", handler(s, func(ctx context.Context, root string, p struct {
		Node fileops.Node `json:"node"`
		Name string       `json:"name"`
	}) (any, error) {
		o, err := ops(ctx, root)
		if err != nil {
			return nil, err
		}
		moved, err := o.Rename(p.Node, p.Name)
		return after(ctx, root, map[string]any{"moved": moved}, err)
	}))

	s.Handle("deleteNodes", handler(s, func(ctx context.Context, root string, p struct {
		Nodes   []fileops.Node `json:"nodes"`
		Exclude bool           `json:"exclude"` // out of the project, kept on disk
	}) (any, error) {
		o, err := ops(ctx, root)
		if err != nil {
			return nil, err
		}
		for _, n := range p.Nodes {
			if p.Exclude {
				err = o.Exclude(n)
			} else {
				err = o.Delete(n)
			}
			if err != nil {
				break
			}
		}
		return after(ctx, root, map[string]any{}, err)
	}))

	s.Handle("moveNodes", handler(s, func(ctx context.Context, root string, p struct {
		Nodes  []fileops.Node `json:"nodes"`
		Target fileops.Node   `json:"target"`
	}) (any, error) {
		o, err := ops(ctx, root)
		if err != nil {
			return nil, err
		}
		var moved []fileops.Renamed
		for _, n := range p.Nodes {
			var m []fileops.Renamed
			m, err = o.Move(n, p.Target)
			moved = append(moved, m...)
			if err != nil {
				break
			}
		}
		return after(ctx, root, map[string]any{"moved": moved}, err)
	}))
}
