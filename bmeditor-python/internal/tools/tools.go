// Package tools installs what the extension runs besides Python itself: uv,
// the language servers, debugpy and py-spy. Everything goes into the
// extension's data folder, never into the user's environment, at versions
// and checksums fixed here.
package tools

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"bmeditor-python/internal/proc"
)

//go:embed tools.txt
var serverReqs []byte

//go:embed debugpy.txt
var debugpyReqs []byte

// The last debugpy for Python 3.8 and 3.9.
//
//go:embed debugpy-old.txt
var debugpyOldReqs []byte

//go:embed pyspy.txt
var pyspyReqs []byte

// Progress says what is being done; pct is -1 when it is not known.
type Progress func(message string, pct int)

// Tools installs into Data. UVPath is the user's own uv, "" to find one.
type Tools struct {
	Data   string
	UVPath string
}

func exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}

// Bin is a program's path inside a virtual environment.
func Bin(venv, name string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts", name+".exe")
	}
	return filepath.Join(venv, "bin", name)
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// FindUV is the uv there is: the user's, or one installed here; "" for none.
func (t Tools) FindUV() string {
	if t.UVPath != "" {
		if isFile(t.UVPath) {
			return t.UVPath
		}
		return ""
	}
	if p, err := exec.LookPath("uv"); err == nil {
		if abs, err := filepath.Abs(p); err == nil {
			return abs
		}
	}
	places := []string{filepath.Join(t.Data, "uv-"+uvVersion, exe("uv"))}
	if h, err := os.UserHomeDir(); err == nil {
		places = append([]string{filepath.Join(h, ".local", "bin", exe("uv")), filepath.Join(h, ".cargo", "bin", exe("uv"))}, places...)
	}
	for _, p := range places {
		if isFile(p) {
			return p
		}
	}
	return ""
}

// UV is FindUV, or uv downloaded from its own release.
func (t Tools) UV(ctx context.Context, progress Progress) (string, error) {
	if p := t.FindUV(); p != "" {
		return p, nil
	}
	if t.UVPath != "" {
		return "", fmt.Errorf("uv is not at %s (Settings, Python, uv path)", t.UVPath)
	}
	unlock, err := lock(ctx, filepath.Join(t.Data, "uv.lock"))
	if err != nil {
		return "", err
	}
	defer unlock()
	if p := t.FindUV(); p != "" { // another window installed it meanwhile
		return p, nil
	}
	return installUV(ctx, t.Data, progress)
}

func tag(reqs []byte) string {
	sum := sha256.Sum256(reqs)
	return hex.EncodeToString(sum[:4])
}

// Servers is the environment with basedpyright and Ruff.
func (t Tools) servers() string { return filepath.Join(t.Data, "servers-"+tag(serverReqs)) }

const complete = ".complete"

func done(dir string) bool { return isFile(filepath.Join(dir, complete)) }

// FindServers is the language servers' environment, "" when not installed.
func (t Tools) FindServers() string {
	if d := t.servers(); done(d) {
		return d
	}
	return ""
}

// Servers installs basedpyright and Ruff unless they are there.
func (t Tools) Servers(ctx context.Context, progress Progress) (string, error) {
	dir := t.servers()
	err := t.once(ctx, dir, progress, func(uv string) error {
		progress("Preparing Python for the language server", -1)
		// Any Python will do; uv downloads one when the machine has none.
		if err := t.uv(ctx, uv, "venv", "--clear", "--python", ">=3.10", dir); err != nil {
			return err
		}
		progress("Downloading basedpyright and Ruff (about 90 MB)", -1)
		return t.pip(ctx, uv, serverReqs, "--python", Bin(dir, "python"))
	})
	return dir, err
}

// Debugpy is the folder to put on PYTHONPATH for that Python ("3.12").
func (t Tools) Debugpy(ctx context.Context, minor string, progress Progress) (string, error) {
	reqs := debugpyReqs
	if n := minorNumber(minor); n < 10 {
		if n < 8 {
			return "", fmt.Errorf("debugging needs Python 3.8 or newer, and this is %s", minor)
		}
		reqs = debugpyOldReqs
	}
	dir := filepath.Join(t.Data, "debugpy-"+minor+"-"+tag(reqs))
	err := t.once(ctx, dir, progress, func(uv string) error {
		progress("Installing debugpy for Python "+minor, -1)
		return t.pip(ctx, uv, reqs, "--target", dir, "--python-version", minor, "--only-binary", ":all:")
	})
	return dir, err
}

func minorNumber(v string) int {
	major, minor, _ := strings.Cut(v, ".")
	if major != "3" {
		return 0
	}
	n, _ := strconv.Atoi(minor)
	return n
}

// PySpy is the profiler that attaches to a running program.
func (t Tools) PySpy(ctx context.Context, progress Progress) (string, error) {
	dir := filepath.Join(t.Data, "py-spy-"+tag(pyspyReqs))
	err := t.once(ctx, dir, progress, func(uv string) error {
		progress("Installing py-spy", -1)
		return t.pip(ctx, uv, pyspyReqs, "--target", dir, "--only-binary", ":all:")
	})
	if err != nil {
		return "", err
	}
	for _, p := range []string{filepath.Join(dir, "bin", exe("py-spy")), filepath.Join(dir, "Scripts", exe("py-spy"))} {
		if isFile(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("py-spy was installed without its program in %s", dir)
}

// once makes dir with install, unless a complete one is there. Windows and
// processes that ask together wait for one install.
func (t Tools) once(ctx context.Context, dir string, progress Progress, install func(uv string) error) error {
	if done(dir) {
		return nil
	}
	uv, err := t.UV(ctx, progress)
	if err != nil {
		return err
	}
	unlock, err := lock(ctx, dir+".lock")
	if err != nil {
		return err
	}
	defer unlock()
	if done(dir) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil { // half an install
		return err
	}
	if err := install(uv); err != nil {
		os.RemoveAll(dir)
		return err
	}
	return os.WriteFile(filepath.Join(dir, complete), nil, 0o644)
}

func (t Tools) pip(ctx context.Context, uv string, reqs []byte, args ...string) error {
	f, err := os.CreateTemp(t.Data, "requirements-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(reqs)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return t.uv(ctx, uv, append([]string{"pip", "install", "--require-hashes", "-r", f.Name()}, args...)...)
}

// uv runs it in the data folder: the user's own uv settings count (a
// company's index), the open project's do not.
func (t Tools) uv(ctx context.Context, uv string, args ...string) error {
	cmd := exec.CommandContext(ctx, uv, args...)
	cmd.Dir = t.Data
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); k != "VIRTUAL_ENV" && k != "UV_PROJECT_ENVIRONMENT" {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	proc.Hide(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("uv %s: %w\n%s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

const lockStale = 30 * time.Second

// lock is held by one process at a time. The holder touches it, so one a
// killed process left is taken over.
func lock(ctx context.Context, path string) (func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	for {
		err := os.Mkdir(path, 0o755)
		if err == nil {
			break
		}
		info, serr := os.Stat(path)
		if serr == nil && time.Since(info.ModTime()) > lockStale {
			os.Remove(path)
			continue
		}
		if serr != nil && !os.IsNotExist(serr) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(lockStale / 6):
				now := time.Now()
				_ = os.Chtimes(path, now, now)
			}
		}
	}()
	return func() { close(stop); os.Remove(path) }, nil
}
