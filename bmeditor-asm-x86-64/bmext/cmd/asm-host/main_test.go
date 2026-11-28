package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadServerReportsProgressAndInstallsAtomically(t *testing.T) {
	const payload = "verified asm-lsp binary"
	archive := makeArchive(t, payload)
	digest := fmt.Sprintf("%x", sha256.Sum256(archive))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(archive)))
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	target := filepath.Join(t.TempDir(), "bin", "asm-lsp")
	var lastDownloaded, lastTotal int64
	err := downloadServer(context.Background(), server.URL, target, digest, func(downloaded, total int64) {
		lastDownloaded, lastTotal = downloaded, total
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != payload {
		t.Fatalf("installed binary = %q, want %q", got, payload)
	}
	if lastDownloaded != int64(len(archive)) || lastTotal != int64(len(archive)) {
		t.Fatalf("final progress = %d/%d, want %d/%d", lastDownloaded, lastTotal, len(archive), len(archive))
	}
}

func TestDownloadServerRejectsChecksumMismatch(t *testing.T) {
	archive := makeArchive(t, "not trusted")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(archive)
	}))
	defer server.Close()

	target := filepath.Join(t.TempDir(), "bin", "asm-lsp")
	if err := downloadServer(context.Background(), server.URL, target, "wrong", nil); err == nil {
		t.Fatal("downloadServer accepted a checksum mismatch")
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("target should not exist after checksum failure, stat error = %v", err)
	}
}

func makeArchive(t *testing.T, payload string) []byte {
	t.Helper()
	var out bytes.Buffer
	gz := gzip.NewWriter(&out)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "asm-lsp", Mode: 0755, Size: int64(len(payload))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte(payload)); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
