package lsp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/model"
	"bmeditor-c/internal/toolchain"
)

// The real clangd reads a database whose flags are in a response file
// (compdb's, for Unreal's long commands): the define and the include
// folder with a space in it come through.
func TestClangd_ReadsFlagsFromAResponseFile(t *testing.T) {
	// Arrange
	bin := toolchain.Clangd("")
	if bin == "" {
		t.Skip("clangd is not installed")
	}
	root := t.TempDir()
	inc := filepath.Join(root, "include dir")
	os.MkdirAll(inc, 0o755)
	os.WriteFile(filepath.Join(inc, "flag.h"), []byte("#define FLAG 7\n"), 0o644)
	main := filepath.Join(root, "main.cpp")
	os.WriteFile(main, []byte("#include \"flag.h\"\n#ifndef FROM_RSP\n#error the response file was not read\n#endif\nint main() { return FLAG; }\n"), 0o644)
	u := model.Unit{File: main, Dir: root, Lang: model.Cpp, Defines: []string{"FROM_RSP=1"}, Includes: []string{inc}}
	for i := range 150 {
		u.Defines = append(u.Defines, fmt.Sprintf("PADDING_TO_MAKE_THE_COMMAND_LONG_%d=1", i))
	}
	style := compdb.GNU
	if strings.Contains(bin, ".exe") {
		style = compdb.MSVC
	}
	dir := filepath.Join(root, "db")
	if _, err := compdb.Write(dir, []model.Command{compdb.Render(u, style, "")}); err != nil {
		t.Fatal(err)
	}
	if raw, _ := os.ReadFile(filepath.Join(dir, compdb.Name)); !strings.Contains(string(raw), ".rsp") {
		t.Fatal("the command was not put in a response file")
	}

	// Act
	out, err := exec.Command(bin, "--compile-commands-dir="+dir, "--check="+main).CombinedOutput()

	// Assert
	if err != nil || !strings.Contains(string(out), "0 errors") {
		t.Fatalf("clangd --check: %v\n%s", err, out)
	}
}
