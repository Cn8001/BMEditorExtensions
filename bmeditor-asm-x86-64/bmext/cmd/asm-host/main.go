package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"github.com/cn8001/bmeditor-asm-x86-64/bmext/host"
)

const release = "https://github.com/bergercookie/asm-lsp/releases/download/v0.10.1"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "lsp" {
		runLSP()
		return
	}
	s := host.New()
	s.Handle("asm/status", func(context.Context, json.RawMessage) (any, error) {
		target, err := serverPath()
		if err != nil {
			return nil, err
		}
		info, err := os.Stat(target)
		executable := err == nil && !info.IsDir()
		executable = executable && info.Size() > 1024*1024
		if executable && runtime.GOOS != "windows" {
			executable = info.Mode().Perm()&0111 != 0
		}
		if executable {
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
		asset, digest := "", ""
		switch runtime.GOOS + "/" + runtime.GOARCH {
		case "linux/amd64":
			asset = "asm-lsp-x86_64-unknown-linux-gnu.tar.gz"
			digest = "2a2f386c10348e365df484d5c66d084813e7dbf8ab4e9eb7a7cc0bb0acf2f8f8"
		case "linux/arm64":
			return nil, &host.Error{Code: "UNSUPPORTED_ARCH", Message: "asm-lsp 0.10.1 has no Linux arm64 release asset."}
		case "darwin/amd64":
			asset = "asm-lsp-x86_64-apple-darwin.tar.gz"
			digest = "900c0c95bb2cf0a65102beb09031496e3ed2d31b85dbbe3ef8cae5ffbe493a07"
		case "darwin/arm64":
			asset = "asm-lsp-aarch64-apple-darwin.tar.gz"
			digest = "affc8917d5bb6f44805c2e964ad07cf7e0799ecfaa7686f7a5cea9efa00bc575"
		default:
			return nil, &host.Error{Code: "UNSUPPORTED_PLATFORM", Message: "No asm-lsp release asset is available for this system."}
		}
		if err := downloadServer(ctx, release+"/"+asset, target, digest, func(downloaded, total int64) {
			_ = s.Notify("asm/downloadProgress", map[string]int64{
				"downloaded": downloaded,
				"total":      total,
			})
		}); err != nil {
			return nil, &host.Error{Code: "DOWNLOAD_FAILED", Message: err.Error()}
		}
		if root := s.Context().Folder; root != "" {
			config := filepath.Join(root, ".asm-lsp.toml")
			if _, err := os.Stat(config); os.IsNotExist(err) {
				content := "[default_config]\nassembler = \"nasm\"\ninstruction_set = \"x86-64\"\n"
				_ = os.WriteFile(config, []byte(content), 0644)
			}
		}
		return map[string]any{"installed": true, "path": target}, nil
	})
	host.Run(s)
}

func runLSP() {
	target, err := serverPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		info, err := os.Stat(target)
		ready := err == nil && !info.IsDir() && info.Size() > 1024*1024
		if ready {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}

	if err := proxyServer(ctx, target); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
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

func downloadServer(ctx context.Context, url, target, expectedDigest string, progress func(downloaded, total int64)) error {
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
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	archive, err := os.CreateTemp(filepath.Dir(target), ".asm-lsp-download-*")
	if err != nil {
		return err
	}
	archivePath := archive.Name()
	defer os.Remove(archivePath)
	defer archive.Close()

	total := resp.ContentLength
	if progress != nil {
		progress(0, total)
	}
	buffer := make([]byte, 32*1024)
	var downloaded int64
	var lastReported int64
	lastNotify := time.Now()
	hasher := sha256.New()
	for {
		n, readErr := resp.Body.Read(buffer)
		if n > 0 {
			written, writeErr := io.MultiWriter(archive, hasher).Write(buffer[:n])
			if writeErr != nil {
				return writeErr
			}
			if written != n {
				return io.ErrShortWrite
			}
			downloaded += int64(n)
			if progress != nil && (downloaded-lastReported >= 128*1024 || time.Since(lastNotify) >= 100*time.Millisecond) {
				progress(downloaded, total)
				lastReported = downloaded
				lastNotify = time.Now()
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return readErr
		}
	}
	if err := archive.Sync(); err != nil {
		return err
	}
	if progress != nil {
		progress(downloaded, total)
	}
	if actualDigest := fmt.Sprintf("%x", hasher.Sum(nil)); actualDigest != expectedDigest {
		return fmt.Errorf("asm-lsp archive checksum mismatch: got %s", actualDigest)
	}

	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	gz, err := gzip.NewReader(archive)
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
		out, err := os.CreateTemp(filepath.Dir(target), ".asm-lsp-*")
		if err != nil {
			return err
		}
		temp := out.Name()
		defer os.Remove(temp)
		_, copyErr := io.Copy(out, tr)
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if closeErr != nil {
			return closeErr
		}
		if err := os.Chmod(temp, 0755); err != nil {
			return err
		}
		if runtime.GOOS == "windows" {
			_ = os.Remove(target)
		}
		if err := os.Rename(temp, target); err != nil {
			return err
		}
		return nil
	}
	return fmt.Errorf("asm-lsp binary not found in downloaded archive")
}
