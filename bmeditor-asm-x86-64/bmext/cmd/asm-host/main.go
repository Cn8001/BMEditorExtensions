package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"bmeditor-asm-x86-64/bmext/host"
)

const release = "https://github.com/bergercookie/asm-lsp/releases/download/v0.10.1"

func main() {
	s := host.New()
	s.Handle("asm/status", func(context.Context, json.RawMessage) (any, error) {
		target, err := serverPath()
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(target)
		if err == nil && !info.IsDir() && info.Mode().Perm()&0111 != 0 {
			return map[string]any{"installed": true, "path": target}, nil
		}
		if runtime.GOOS == "windows" {
			return map[string]any{"installed": false, "reason": "The Windows asm-lsp binary is not bundled."}, nil
		}
		return map[string]any{"installed": false, "reason": "Download asm-lsp 0.10.1 to enable assembly language-server features."}, nil
	})
	s.Handle("asm/download", func(ctx context.Context, _ json.RawMessage) (any, error) {
		target, err := serverPath()
		if err != nil {
			return nil, err
		}
		if runtime.GOOS == "windows" {
			return nil, &host.Error{Code: "WINDOWS_NOT_DOWNLOADED", Message: "A Windows asm-lsp binary must be bundled before first use."}
		}
		asset := ""
		switch runtime.GOOS + "/" + runtime.GOARCH {
		case "linux/amd64":
			asset = "asm-lsp-x86_64-unknown-linux-gnu.tar.gz"
		case "linux/arm64":
			return nil, &host.Error{Code: "UNSUPPORTED_ARCH", Message: "asm-lsp 0.10.1 has no Linux arm64 release asset."}
		case "darwin/amd64":
			asset = "asm-lsp-x86_64-apple-darwin.tar.gz"
		case "darwin/arm64":
			asset = "asm-lsp-aarch64-apple-darwin.tar.gz"
		default:
			return nil, &host.Error{Code: "UNSUPPORTED_PLATFORM", Message: "No asm-lsp release asset is available for this system."}
		}
		if err := downloadServer(ctx, release+"/"+asset, target); err != nil {
			return nil, &host.Error{Code: "DOWNLOAD_FAILED", Message: err.Error()}
		}
		return map[string]any{"installed": true, "path": target}, nil
	})
	host.Run(s)
}

func serverPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	name := "asm-lsp-" + runtime.GOOS + "-" + runtime.GOARCH
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return filepath.Join(filepath.Dir(exe), name), nil
}

func downloadServer(ctx context.Context, url, target string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("download failed: %s", resp.Status)
	}
	gz, err := gzip.NewReader(resp.Body)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if filepath.Base(h.Name) != "asm-lsp" {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0755)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, tr)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		return nil
	}
	return fmt.Errorf("asm-lsp binary not found in downloaded archive")
}
