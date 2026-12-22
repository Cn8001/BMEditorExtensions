// Package testkit is what the end-to-end tests share: the real tools,
// installed once per machine as the extension installs them. Tests skip
// without uv, and with -short.
package testkit

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/tools"
)

func Tools(t *testing.T) tools.Tools {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end")
	}
	if _, err := exec.LookPath("uv"); err != nil {
		t.Skip("uv is not installed")
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skip(err)
	}
	dir := filepath.Join(cache, "bmeditor-python-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return tools.Tools{Data: dir}
}

func Quiet(string, int) {}

func Context(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	return ctx
}

// Venv makes root/.venv with packages in it.
func Venv(t *testing.T, root string, packages ...string) interp.Interpreter {
	t.Helper()
	uv := Tools(t).FindUV()
	run := func(args ...string) {
		cmd := exec.CommandContext(Context(t), uv, args...)
		cmd.Dir = root
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("uv %v: %v\n%s", args, err, out)
		}
	}
	venv := filepath.Join(root, ".venv")
	run("venv", "-q", "--no-project", venv)
	if len(packages) > 0 {
		run(append([]string{"pip", "install", "-q", "--python", interp.In(venv)}, packages...)...)
	}
	i, err := interp.Probe(Context(t), interp.In(venv))
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// Write writes files under dir, by slash-separated name.
func Write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, text := range files {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
