// Package clangd installs clangd when the machine has none: LLVM's own
// release build, from github.com/clangd/clangd, into the extension's data
// folder. The editor's C and C++ need nothing else installed by hand.
package clangd

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Version is the clangd installed. A new one is a new version here and its
// archives' sums, from the release's page.
const Version = "23.1.0"

// Asset is one release archive.
type Asset struct {
	Version string
	URL     string
	SHA256  string
	Size    int64
}

const base = "https://github.com/clangd/clangd/releases/download/" + Version + "/"

var (
	linux   = Asset{Version, base + "clangd-linux-" + Version + ".zip", "e53b1a96196095faedb7642cf64964f7fb9ad4a0c1f00dd2c172a3d9dcbafdfd", 117949007}
	mac     = Asset{Version, base + "clangd-mac-" + Version + ".zip", "1082e6638223b785ca2daf0939f13afcd0bb95c84ee9a4bbaff4745365159253", 100060151}
	windows = Asset{Version, base + "clangd-windows-" + Version + ".zip", "23412a240756a162e7b98a282f36aa2a23a88db5ce16a0cbc4fef7253768c810", 29690805}
)

// For is the archive for a system. LLVM builds Linux for x86-64 only;
// Windows on Arm runs the x86-64 build.
func For(goos, goarch string) (Asset, bool) {
	switch goos + "/" + goarch {
	case "linux/amd64":
		return linux, true
	case "darwin/amd64", "darwin/arm64":
		return mac, true
	case "windows/amd64", "windows/arm64":
		return windows, true
	}
	return Asset{}, false
}

// Dir is where clangd is installed: a folder per version, clangd_<v>, as
// the archive has it.
func Dir(data string) string { return filepath.Join(data, "clangd") }

// Installed is the newest clangd Install put in data, "" when none.
func Installed(data string) string {
	matches, _ := filepath.Glob(filepath.Join(Dir(data), "clangd_*", "bin", "clangd"+exe()))
	if len(matches) == 0 {
		return ""
	}
	return matches[len(matches)-1]
}

// Progress is told how much of the archive has come.
type Progress func(done, total int64)

// Install downloads a, checks its sum and unpacks it into Dir(data). It
// answers the clangd it installed. Two installs at once (two windows) do
// not spoil each other: each unpacks into a folder of its own, and the
// first to finish wins.
func Install(ctx context.Context, data string, a Asset, progress Progress) (string, error) {
	dir := Dir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	archive, err := os.CreateTemp(dir, "download-*.zip")
	if err != nil {
		return "", err
	}
	defer os.Remove(archive.Name())
	err = download(ctx, a, archive, progress)
	if cerr := archive.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", err
	}
	part, err := os.MkdirTemp(dir, "part-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(part)
	if err := unzip(archive.Name(), part); err != nil {
		return "", fmt.Errorf("unpack clangd: %w", err)
	}
	name := "clangd_" + a.Version
	if _, err := os.Stat(filepath.Join(part, name, "bin", "clangd"+exe())); err != nil {
		return "", fmt.Errorf("the clangd archive has no %s/bin/clangd", name)
	}
	final := filepath.Join(dir, name)
	if err := os.Rename(filepath.Join(part, name), final); err != nil {
		if _, serr := os.Stat(filepath.Join(final, "bin", "clangd"+exe())); serr != nil {
			return "", err
		}
	}
	return filepath.Join(final, "bin", "clangd"+exe()), nil
}

func download(ctx context.Context, a Asset, to io.Writer, progress Progress) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("download clangd: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("download clangd: %s", res.Status)
	}
	total := a.Size
	if total <= 0 {
		total = res.ContentLength
	}
	h := sha256.New()
	var done int64
	buf := make([]byte, 256<<10)
	last := time.Time{}
	for {
		n, rerr := res.Body.Read(buf)
		if n > 0 {
			if _, err := to.Write(buf[:n]); err != nil {
				return err
			}
			h.Write(buf[:n])
			done += int64(n)
			if progress != nil && time.Since(last) > 200*time.Millisecond {
				last = time.Now()
				progress(done, total)
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return fmt.Errorf("download clangd: %w", rerr)
		}
	}
	if progress != nil {
		progress(done, total)
	}
	if got := hex.EncodeToString(h.Sum(nil)); !strings.EqualFold(got, a.SHA256) {
		return errors.New("download clangd: the archive is not the one released (its checksum differs)")
	}
	return nil
}

// client gives up on a download that stalls, not on a slow one.
var client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second}}

// unzip unpacks archive into dir; a name that would leave dir is refused.
func unzip(archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		to := filepath.Join(dir, filepath.FromSlash(f.Name))
		if rel, err := filepath.Rel(dir, to); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(f.Name) {
			return fmt.Errorf("%s leaves the folder", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(to, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if f.Mode()&0o111 != 0 || strings.Contains(filepath.ToSlash(f.Name), "/bin/") {
			mode = 0o755
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err == nil {
			_, err = io.Copy(w, r)
			if cerr := w.Close(); err == nil {
				err = cerr
			}
		}
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func exe() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}
