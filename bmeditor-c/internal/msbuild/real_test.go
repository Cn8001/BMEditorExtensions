package msbuild

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"bmeditor-c/internal/model"
	"bmeditor-c/internal/provider"
	"bmeditor-c/internal/settings"
)

// TestRealSolution opens the solution in BMX_C_SOLUTION_DIR, an Unreal
// project's say, and reports how long it takes and how big it is. It is
// for a real machine and skipped elsewhere.
func TestRealSolution(t *testing.T) {
	root := os.Getenv("BMX_C_SOLUTION_DIR")
	if root == "" {
		t.Skip("BMX_C_SOLUTION_DIR is not set")
	}
	start := time.Now()
	ws, err := Provider{}.Load(t.Context(), root, provider.Options{Settings: settings.Defaults()})
	if err != nil {
		t.Fatal(err)
	}
	loaded := time.Since(start)
	tree, _ := json.Marshal(ws)
	start = time.Now()
	cmds, err := Provider{}.Commands(t.Context(), ws, provider.Options{})
	if err != nil {
		t.Fatal(err)
	}
	db, _ := json.Marshal(cmds)
	t.Logf("load %v, workspace %d KB, %d commands (%d KB) in %v", loaded, len(tree)>>10, len(cmds), len(db)>>10, time.Since(start))
	var walk func([]*model.Item)
	walk = func(items []*model.Item) {
		for _, it := range items {
			walk(it.Children)
			if !it.Deferred {
				continue
			}
			start := time.Now()
			got, err := Provider{}.Items(t.Context(), ws, it.Path)
			if err != nil {
				t.Fatalf("%s: %v", it.Name, err)
			}
			raw, _ := json.Marshal(got)
			t.Logf("opening %s: %d items (%d KB) in %v", it.Name, len(got), len(raw)>>10, time.Since(start))
		}
	}
	walk(ws.Solution.Items)
}
