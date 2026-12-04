package compdb

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"bmeditor-c/internal/model"
)

// Long command lines go in response files: an Unreal game's sources each
// have hundreds of include folders, the same for every file of a module,
// and written out in full the database grew to megabytes clangd took long
// to read. Each distinct set of flags is written once, named by its
// content, and the commands name it (@file), which clangd expands as it
// reads the database.

// rspFolder is where they are, beside the database.
const rspFolder = "flags"

// rspOver is how long a command's flags are before they go in a file.
const rspOver = 2048

// factor moves the flags of long commands into response files: it answers
// the commands as they are written and the files, by path.
func factor(dir string, cmds []model.Command) ([]model.Command, map[string]string) {
	files := map[string]string{}
	out := make([]model.Command, len(cmds))
	for i, c := range cmds {
		out[i] = c
		head, flags, tail := split(c.Arguments)
		if size(flags) <= rspOver {
			continue
		}
		body := rspBody(flags)
		sum := sha256.Sum256([]byte(body))
		path := filepath.Join(dir, rspFolder, hex.EncodeToString(sum[:8])+".rsp")
		files[path] = body
		args := append([]string{}, head...)
		args = append(args, "@"+path)
		out[i].Arguments = append(args, tail...)
	}
	return out, files
}

// split is a command's compiler, its flags, and what names the file: the
// last -c or /c and after it, or the last argument.
func split(args []string) (head, flags, tail []string) {
	if len(args) < 2 {
		return args, nil, nil
	}
	end := len(args) - 1
	for i := len(args) - 1; i > 0; i-- {
		if args[i] == "-c" || args[i] == "/c" {
			end = i
			break
		}
	}
	return args[:1], args[1:end], args[end:]
}

func size(args []string) int {
	n := 0
	for _, a := range args {
		n += len(a) + 1
	}
	return n
}

// rspBody is one argument a line, quoted as clangd reads a response file
// on this system: Windows' rules there, the GNU ones elsewhere.
func rspBody(args []string) string {
	var b strings.Builder
	for _, a := range args {
		if runtime.GOOS == "windows" {
			b.WriteString(windowsQuote(a))
		} else {
			b.WriteString(gnuQuote(a))
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// gnuQuote: in double quotes, a backslash escapes the next character.
func gnuQuote(a string) string {
	if a != "" && !strings.ContainsAny(a, " \t\n\r\"'\\") {
		return a
	}
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(a) + `"`
}

// windowsQuote is the Windows command line's quoting (CommandLineToArgvW):
// backslashes are themselves, unless a quote follows them.
func windowsQuote(a string) string {
	if a != "" && !strings.ContainsAny(a, " \t\n\r\"") {
		return a
	}
	var b strings.Builder
	b.WriteByte('"')
	slashes := 0
	for i := 0; i < len(a); i++ {
		switch a[i] {
		case '\\':
			slashes++
		case '"':
			b.WriteString(strings.Repeat(`\`, slashes*2+1))
			b.WriteByte('"')
			slashes = 0
			continue
		default:
			b.WriteString(strings.Repeat(`\`, slashes))
			slashes = 0
			b.WriteByte(a[i])
			continue
		}
	}
	b.WriteString(strings.Repeat(`\`, slashes*2))
	b.WriteByte('"')
	return b.String()
}

// writeFlags writes the response files that are not there yet, and
// removes the ones no command names any more.
func writeFlags(dir string, files map[string]string) error {
	folder := filepath.Join(dir, rspFolder)
	if len(files) > 0 {
		if err := os.MkdirAll(folder, 0o755); err != nil {
			return err
		}
	}
	for path, body := range files {
		if old, err := os.ReadFile(path); err == nil && string(old) == body {
			continue
		}
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, []byte(body), 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			return err
		}
	}
	old, _ := filepath.Glob(filepath.Join(folder, "*.rsp"))
	for _, path := range old {
		if _, ok := files[path]; !ok {
			os.Remove(path)
		}
	}
	return nil
}
