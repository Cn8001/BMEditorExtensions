package compdb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"bmeditor-c/internal/model"
)

// long is a command as an Unreal game's: hundreds of include folders.
func long(file string, define string) model.Command {
	args := []string{"clang-cl", "--driver-mode=cl", "/TP", "/D" + define}
	for i := range 200 {
		args = append(args, `/IC:\Program Files\Epic Games\UE_5.8\Engine\Source\Runtime\Module`+strings.Repeat("x", i%7)+`\Public`)
	}
	return model.Command{Directory: "/p", File: file, Arguments: append(args, "/c", file)}
}

func TestWrite_LongCommandsShareAResponseFile(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	short := model.Command{Directory: "/p", File: "/p/s.c", Arguments: []string{"clang", "-DX", "-c", "/p/s.c"}}
	cmds := []model.Command{long("/p/a.cpp", "A"), long("/p/b.cpp", "A"), short}

	// Act
	if _, err := Write(dir, cmds); err != nil {
		t.Fatal(err)
	}

	// Assert
	var written []model.Command
	raw, _ := os.ReadFile(filepath.Join(dir, Name))
	if err := json.Unmarshal(raw, &written); err != nil {
		t.Fatal(err)
	}
	a, b := written[0].Arguments, written[1].Arguments
	if len(a) != 4 || a[0] != "clang-cl" || !strings.HasPrefix(a[1], "@") || a[2] != "/c" || a[3] != "/p/a.cpp" || a[1] != b[1] {
		t.Fatalf("the long commands are %q and %q", a, b)
	}
	if !reflect.DeepEqual(written[2].Arguments, short.Arguments) {
		t.Fatalf("a short command changed: %q", written[2].Arguments)
	}
	body, err := os.ReadFile(a[1][1:])
	if err != nil {
		t.Fatal(err)
	}
	if got := tokenize(string(body)); !reflect.DeepEqual(got, cmds[0].Arguments[1:len(cmds[0].Arguments)-2]) {
		t.Fatalf("the response file reads back as %q", got)
	}
	if len(raw) > 2000 {
		t.Fatalf("the database is %d bytes", len(raw))
	}
}

func TestWrite_RemovesResponseFilesNoLongerNamed(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	Write(dir, []model.Command{long("/p/a.cpp", "A")})
	before, _ := filepath.Glob(filepath.Join(dir, rspFolder, "*.rsp"))

	// Act
	changed, err := Write(dir, []model.Command{long("/p/a.cpp", "B")})

	// Assert
	after, _ := filepath.Glob(filepath.Join(dir, rspFolder, "*.rsp"))
	if err != nil || !changed {
		t.Fatalf("changed flags: %v %v", changed, err)
	}
	if len(before) != 1 || len(after) != 1 || before[0] == after[0] {
		t.Fatalf("response files before %q, after %q", before, after)
	}
	if changed, _ := Write(dir, []model.Command{long("/p/a.cpp", "B")}); changed {
		t.Fatal("the same commands again changed the database")
	}
}

func TestQuote_ReadsBackAsClangReadsIt(t *testing.T) {
	for _, a := range []string{
		`/IC:\Program Files\Epic Games\UE_5.8\Engine`,
		`/DNAME="a value"`,
		`C:\dir\`,
		`C:\dir with space\`,
		`back\\slashes\\" and "quotes`,
		`plain`,
		``,
		`it's`,
	} {
		if got := windowsTokens(windowsQuote(a)); len(got) != 1 || got[0] != a {
			t.Errorf("windows: %s is written %s and read as %q", a, windowsQuote(a), got)
		}
		if got := gnuTokens(gnuQuote(a)); len(got) != 1 || got[0] != a {
			t.Errorf("gnu: %s is written %s and read as %q", a, gnuQuote(a), got)
		}
	}
}

// tokenize reads a response file as clangd does on this system.
func tokenize(s string) []string {
	if runtime.GOOS == "windows" {
		return windowsTokens(s)
	}
	return gnuTokens(s)
}

// gnuTokens is llvm::cl::TokenizeGNUCommandLine: quotes group, and a
// backslash takes the next character as it is, in quotes too.
func gnuTokens(s string) []string {
	var out []string
	var cur strings.Builder
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			in = true
		case c == '"' || c == '\'':
			in = true
			for i++; i < len(s) && s[i] != c; i++ {
				if s[i] == '\\' && i+1 < len(s) {
					i++
				}
				cur.WriteByte(s[i])
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// windowsTokens is CommandLineToArgvW's rules, as
// llvm::cl::TokenizeWindowsCommandLine has them.
func windowsTokens(s string) []string {
	var out []string
	var cur strings.Builder
	in, quoted := false, false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case !quoted && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		case c == '\\':
			n := 0
			for i < len(s) && s[i] == '\\' {
				n++
				i++
			}
			if i < len(s) && s[i] == '"' {
				cur.WriteString(strings.Repeat(`\`, n/2))
				if n%2 == 1 {
					cur.WriteByte('"')
				} else {
					quoted = !quoted
				}
			} else {
				cur.WriteString(strings.Repeat(`\`, n))
				i--
			}
			in = true
		case c == '"':
			quoted = !quoted
			in = true
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}
