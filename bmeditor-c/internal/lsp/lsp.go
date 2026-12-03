// Package lsp is c-host's lsp mode: the editor starts it as the language
// server of C and C++, one process for both. It starts clangd on the
// workspace's compilation database, relays the protocol both ways, and
// starts clangd again when asked (RestartMethod) or when it crashes,
// without the editor noticing more than a moment's pause.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/frame"
	"bmeditor-c/internal/providers"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

const (
	noFolder = "Open a folder of C or C++ code before starting clangd."
	missing  = "clangd was not found. Install LLVM's clangd (Linux: your package manager's clangd; Windows: the LLVM installer or Visual Studio's C++ Clang tools; macOS: brew install llvm), or set its path in Settings (C/C++ > clangd path), then reload the window."
)

// Run serves the editor on stdin and stdout.
func Run() error {
	in := bufio.NewReader(os.Stdin)
	out := frame.NewWriter(os.Stdout)
	first, err := frame.Read(in)
	if err != nil {
		return err
	}
	root := rootOf(first)
	if root == "" {
		_ = refuse(out, first, noFolder)
		return errors.New("no workspace folder")
	}
	data, err := settings.Data()
	if err != nil {
		_ = refuse(out, first, err.Error())
		return err
	}
	o := options{log: os.Stderr}
	launch := func() (*exec.Cmd, error) {
		// Settings are read at every start, so a restart takes new ones.
		s := settings.Load(data, root)
		bin := toolchain.Clangd(s.ClangdPath)
		if bin == "" {
			return nil, errors.New(missing)
		}
		dir := database(data, root, s)
		cmd := exec.Command(bin, Args(s, dir, drivers(dir))...)
		cmd.Dir = root
		return cmd, nil
	}
	s := settings.Load(data, root)
	o.inactive = s.InactiveRegions
	if toolchain.Clangd(s.ClangdPath) == "" {
		_ = refuse(out, first, missing)
		return errors.New("clangd not found")
	}
	o.launch = launch
	return serve(in, out, first, o)
}

// database is the folder of the workspace's compilation database. The
// backend writes it; when clangd starts first, it is written here.
func database(data, root string, s settings.Settings) string {
	dir := settings.Folder(data, root)
	if _, err := os.Stat(filepath.Join(dir, compdb.Name)); err == nil {
		return dir
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	if ws, p, err := providers.Open(ctx, root, s); err == nil {
		_, _, _ = providers.Regenerate(ctx, p, ws, s, data)
	}
	return dir
}

// drivers are the compilers of the database, for --query-driver: clangd
// asks them for their own include folders (a cross gcc's, MinGW's).
func drivers(dir string) []string {
	cmds, err := compdb.Read(filepath.Join(dir, compdb.Name))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, c := range cmds {
		if len(c.Arguments) == 0 {
			continue
		}
		bin := c.Arguments[0]
		if !filepath.IsAbs(bin) {
			found, err := exec.LookPath(bin)
			if err != nil {
				continue
			}
			bin = found
		}
		if base := strings.ToLower(filepath.Base(bin)); strings.HasPrefix(base, "clang-cl") || strings.HasPrefix(base, "cl.") || base == "cl" {
			continue // clangd knows MSVC's folders without asking
		}
		if !seen[bin] {
			seen[bin] = true
			out = append(out, filepath.ToSlash(bin))
		}
	}
	return out
}

// Args are clangd's arguments: the settings', and the user's own clangd
// arguments, which replace one of these they name again (clangd refuses a
// flag given twice).
func Args(s settings.Settings, dir string, drivers []string) []string {
	ours := []string{
		"--compile-commands-dir=" + dir,
		"--background-index",
		"--header-insertion=" + or(s.HeaderInsertion, "never"),
		"--completion-style=" + or(s.CompletionStyle, "detailed"),
		"--clang-tidy=" + map[bool]string{true: "true", false: "false"}[s.ClangTidy],
		"--log=error",
	}
	if len(drivers) > 0 {
		ours = append(ours, "--query-driver="+strings.Join(drivers, ","))
	}
	theirs := map[string]bool{}
	for _, a := range s.ClangdArgs {
		theirs[flag(a)] = true
	}
	var out []string
	for _, a := range ours {
		if !theirs[flag(a)] {
			out = append(out, a)
		}
	}
	return append(out, s.ClangdArgs...)
}

// flag is an argument's name: --log=error is log.
func flag(a string) string {
	name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
	return name
}

func or(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// rootOf is the folder of the editor's initialize request.
func rootOf(body []byte) string {
	var req struct {
		Params struct {
			RootURI          string `json:"rootUri"`
			RootPath         string `json:"rootPath"`
			WorkspaceFolders []struct {
				URI string `json:"uri"`
			} `json:"workspaceFolders"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	uri := req.Params.RootURI
	if uri == "" && len(req.Params.WorkspaceFolders) > 0 {
		uri = req.Params.WorkspaceFolders[0].URI
	}
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return req.Params.RootPath
	}
	path := u.Path
	if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}
