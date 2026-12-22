package tools

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractTakesOnlyTheProgram(t *testing.T) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for _, n := range []string{"../../evil", "uv-x/uvx", "uv-x/uv"} {
		_ = w.WriteHeader(&tar.Header{Name: n, Mode: 0o755, Size: int64(len(n)), Typeflag: tar.TypeReg})
		_, _ = w.Write([]byte(n))
	}
	w.Close()
	z.Close()
	dir := t.TempDir()
	in := filepath.Join(dir, "a.tgz")
	if err := os.WriteFile(in, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(in)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	to := filepath.Join(dir, "uv")
	if err := extract(f, false, "uv", to); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(to); string(got) != "uv-x/uv" {
		t.Errorf("%q", got)
	}
	if list, _ := os.ReadDir(dir); len(list) != 2 {
		t.Errorf("more was written: %v", list)
	}
}

func TestDownloadRefusesAnotherSum(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("x")) }))
	defer s.Close()
	var b bytes.Buffer
	if err := download(context.Background(), s.URL, "00", &b, func(string, int) {}); err == nil {
		t.Error("a file with another checksum was taken")
	}
}
