package tools

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"time"
)

// uvVersion is the uv downloaded when the machine has none. A new one is a
// new version here and its archives' sums, from the release's page.
const uvVersion = "0.13.1"

type asset struct{ file, sum string }

var uvAssets = map[string]asset{
	"linux/amd64":   {"uv-x86_64-unknown-linux-musl.tar.gz", "6c86040a8f045ab9adc9e3ec4cdafa03fd00e9a988ed2bf28971c7fc2d0debd0"},
	"linux/arm64":   {"uv-aarch64-unknown-linux-musl.tar.gz", "345a8308e4d1835cdfaadf692836fd3137a6d45864773f05ad7bf59442b1ba16"},
	"darwin/amd64":  {"uv-x86_64-apple-darwin.tar.gz", "bb7b805bdcf3d0bc8c74ceb94569e6b3e8aa35bd492acdbb9d46bf46d9d4ff6b"},
	"darwin/arm64":  {"uv-aarch64-apple-darwin.tar.gz", "cfe454573412ff7380d15fc7dae5997ab53ffce72fce0a78e91ddbc84001acd2"},
	"windows/amd64": {"uv-x86_64-pc-windows-msvc.zip", "3b2661a463a5baea7f5076ea2b25ab71d77f36a6c0d809e5350651792f80a672"},
}

// client gives up on a download that stalls, not on a slow one.
var client = &http.Client{Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second}}

func installUV(ctx context.Context, data string, progress Progress) (string, error) {
	arch := runtime.GOARCH
	if runtime.GOOS == "windows" {
		arch = "amd64" // Windows on Arm runs it too
	}
	a, ok := uvAssets[runtime.GOOS+"/"+arch]
	if !ok {
		return "", fmt.Errorf("there is no uv for %s/%s to download: install uv yourself and set its path in Settings, Python", runtime.GOOS, arch)
	}
	archive, err := os.CreateTemp(data, "uv-*.download")
	if err != nil {
		return "", err
	}
	defer os.Remove(archive.Name())
	defer archive.Close()
	url := "https://github.com/astral-sh/uv/releases/download/" + uvVersion + "/" + a.file
	if err := download(ctx, url, a.sum, archive, progress); err != nil {
		return "", fmt.Errorf("download uv: %w", err)
	}
	dir := filepath.Join(data, "uv-"+uvVersion)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	to := filepath.Join(dir, exe("uv"))
	part := to + ".part"
	defer os.Remove(part)
	if err := extract(archive, filepath.Ext(a.file) == ".zip", exe("uv"), part); err != nil {
		return "", fmt.Errorf("unpack uv: %w", err)
	}
	return to, os.Rename(part, to)
}

func download(ctx context.Context, url, sum string, to io.Writer, progress Progress) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	h := sha256.New()
	c := &counter{total: res.ContentLength, last: -1, progress: progress}
	if _, err := io.Copy(io.MultiWriter(to, h, c), res.Body); err != nil {
		return err
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("the archive is not the one released (its checksum differs)")
	}
	return nil
}

type counter struct {
	done, total int64
	last        int
	progress    Progress
}

func (c *counter) Write(b []byte) (int, error) {
	c.done += int64(len(b))
	if c.total > 0 {
		if pct := int(c.done * 100 / c.total); pct != c.last {
			c.last = pct
			c.progress("Downloading uv", pct)
		}
	}
	return len(b), nil
}

// extract writes the one program named name in the archive to path to;
// nothing else is unpacked, so no name in it can lead outside.
func extract(archive *os.File, isZip bool, name, to string) error {
	if isZip {
		info, err := archive.Stat()
		if err != nil {
			return err
		}
		z, err := zip.NewReader(archive, info.Size())
		if err != nil {
			return err
		}
		for _, f := range z.File {
			if path.Base(f.Name) == name && f.Mode().IsRegular() {
				r, err := f.Open()
				if err != nil {
					return err
				}
				defer r.Close()
				return program(r, to)
			}
		}
		return fmt.Errorf("no %s in the archive", name)
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return err
	}
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if err == io.EOF {
			return fmt.Errorf("no %s in the archive", name)
		}
		if err != nil {
			return err
		}
		if path.Base(h.Name) == name && h.Typeflag == tar.TypeReg {
			return program(tr, to)
		}
	}
}

func program(r io.Reader, to string) error {
	w, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, err = io.Copy(w, r)
	if cerr := w.Close(); err == nil {
		err = cerr
	}
	return err
}
