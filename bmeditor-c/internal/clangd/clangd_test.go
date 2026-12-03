package clangd

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// release is an archive laid out as clangd's: clangd_<v>/bin/clangd and
// its headers.
func release(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func serve(t *testing.T, body []byte) (Asset, *int) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	sum := sha256.Sum256(body)
	return Asset{Version: "9.9.9", URL: srv.URL + "/clangd.zip", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}, &hits
}

func bin() string { return "clangd" + exe() }

func TestInstall(t *testing.T) {
	data := t.TempDir()
	a, _ := serve(t, release(t, map[string]string{
		"clangd_9.9.9/bin/" + bin():                 "#!/bin/sh\n",
		"clangd_9.9.9/lib/clang/9/include/stddef.h": "// stddef",
		"clangd_9.9.9/LICENSE.TXT":                  "license",
	}))
	if Installed(data) != "" {
		t.Fatal("a fresh folder has a clangd")
	}
	var last [2]int64
	got, err := Install(context.Background(), data, a, func(done, total int64) { last = [2]int64{done, total} })
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(data, "clangd", "clangd_9.9.9", "bin", bin())
	if got != want || Installed(data) != want {
		t.Fatalf("installed %q, found %q, want %q", got, Installed(data), want)
	}
	if last[0] != a.Size || last[1] != a.Size {
		t.Errorf("progress ended at %v, want %d of %d", last, a.Size, a.Size)
	}
	if _, err := os.Stat(filepath.Join(data, "clangd", "clangd_9.9.9", "lib", "clang", "9", "include", "stddef.h")); err != nil {
		t.Error("the headers clangd needs were not unpacked:", err)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(want); info.Mode()&0o111 == 0 {
			t.Errorf("clangd is not executable: %v", info.Mode())
		}
	}
	left, _ := os.ReadDir(filepath.Join(data, "clangd"))
	if len(left) != 1 {
		t.Errorf("the download or the unpacking was left behind: %v", left)
	}
	// Installing again, as a second window would, keeps the first.
	if again, err := Install(context.Background(), data, a, nil); err != nil || again != want {
		t.Errorf("a second install: %q, %v", again, err)
	}
}

func TestInstall_RefusesAnArchiveOtherThanTheReleased(t *testing.T) {
	data := t.TempDir()
	a, _ := serve(t, release(t, map[string]string{"clangd_9.9.9/bin/" + bin(): "x"}))
	a.SHA256 = strings.Repeat("0", 64)
	if _, err := Install(context.Background(), data, a, nil); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("want a checksum error, got %v", err)
	}
	if Installed(data) != "" {
		t.Error("a bad archive was installed")
	}
}

func TestInstall_RefusesNamesOutsideTheFolder(t *testing.T) {
	data := t.TempDir()
	a, _ := serve(t, release(t, map[string]string{"clangd_9.9.9/bin/" + bin(): "x", "../../evil": "x"}))
	if _, err := Install(context.Background(), data, a, nil); err == nil {
		t.Fatal("an archive leaving its folder was unpacked")
	}
	if _, err := os.Stat(filepath.Join(data, "..", "evil")); err == nil {
		t.Error("evil was written")
	}
}

func TestInstall_ArchiveWithoutClangd(t *testing.T) {
	a, _ := serve(t, release(t, map[string]string{"other/README": "x"}))
	if _, err := Install(context.Background(), t.TempDir(), a, nil); err == nil {
		t.Fatal("an archive without clangd counted as installed")
	}
}

func TestFor(t *testing.T) {
	for _, c := range []struct {
		os, arch string
		ok       bool
		name     string
	}{
		{"linux", "amd64", true, "clangd-linux-"},
		{"linux", "arm64", false, ""},
		{"darwin", "arm64", true, "clangd-mac-"},
		{"windows", "amd64", true, "clangd-windows-"},
		{"windows", "arm64", true, "clangd-windows-"},
	} {
		a, ok := For(c.os, c.arch)
		if ok != c.ok || !strings.Contains(a.URL, c.name) {
			t.Errorf("%s/%s: %v %q", c.os, c.arch, ok, a.URL)
		}
		if ok && (len(a.SHA256) != 64 || a.Size <= 0 || a.Version != Version) {
			t.Errorf("%s/%s: %+v", c.os, c.arch, a)
		}
	}
}
