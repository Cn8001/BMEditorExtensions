package job

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestBatchLine_QuotesTheWholeAndWhatNeedsIt(t *testing.T) {
	got := batchLine(`C:\Windows\cmd.exe`, `C:\Program Files\UE\Build.bat`, []string{"-game", `-project=C:\My Game\A.uproject`, `-out=C:\R&D\`})

	want := `"C:\Windows\cmd.exe" /d /s /c ""C:\Program Files\UE\Build.bat" -game "-project=C:\My Game\A.uproject" "-out=C:\R&D\\""`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestStart_AScriptInAFolderWithSpaces(t *testing.T) {
	// Arrange
	dir := filepath.Join(t.TempDir(), "Program Files (x86)")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	bin, text := filepath.Join(dir, "run.sh"), "#!/bin/sh\necho \"$2\"\nexit 3\n"
	if runtime.GOOS == "windows" {
		bin, text = filepath.Join(dir, "run.bat"), "@echo off\r\necho %~2\r\nexit /b 3\r\n"
	}
	if err := os.WriteFile(bin, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
	var out []string
	done := make(chan error, 1)

	// Act
	err := new(Runner).Start(bin, dir, "it", []string{"-a", "R&D My Game"}, func(l Line) { out = append(out, l.Text) }, func(err error) { done <- err })
	if err != nil {
		t.Fatal(err)
	}
	end := <-done

	// Assert
	if end == nil || end.Error() != "exit status 3" {
		t.Errorf("ended with %v, want exit status 3", end)
	}
	if runtime.GOOS == "windows" {
		// echo reads the & again; that the script got this far is the point.
		return
	}
	if !slices.Equal(out, []string{"R&D My Game"}) {
		t.Errorf("wrote %q", out)
	}
}
