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
	"slices"
	"strings"
	"time"

	release "bmeditor-c/internal/clangd" // LLVM's clangd release, installed
	"bmeditor-c/internal/compdb"
	"bmeditor-c/internal/frame"
	"bmeditor-c/internal/providers"
	"bmeditor-c/internal/settings"
	"bmeditor-c/internal/toolchain"
)

const (
	noFolder = "Open a folder of C or C++ code before starting clangd."
	manual   = "Install LLVM's clangd (Linux: your package manager's clangd; Windows: the LLVM installer or Visual Studio's C++ Clang tools; macOS: brew install llvm), or set its path in Settings (C/C++ > clangd path), then reload the window."
	missing  = "clangd was not found. " + manual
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
	o := options{log: os.Stderr, parseAfter: time.Second}
	launch := func() (*exec.Cmd, error) {
		// Settings are read at every start, so a restart takes new ones.
		s := settings.Load(data, root)
		bin := toolchain.Clangd(s.ClangdPath)
		if bin == "" {
			return nil, errors.New(missing)
		}
		dir := settings.Folder(data, root)
		cmd := exec.Command(bin, Args(s, dir, drivers(dir))...)
		cmd.Dir = root
		return cmd, nil
	}
	s := settings.Load(data, root)
	o.inactive = s.InactiveRegions
	o.userLimit = slices.ContainsFunc(s.ClangdArgs, func(a string) bool { return flag(a) == "limit-results" })
	o.launch = launch
	o.status = func() string { return settings.Load(data, root).ClangdStatus }
	// The database is written meanwhile when the backend has not yet: the
	// editor waits only seconds for clangd's answer, and reading a solution
	// or running make can take longer.
	o.prepare = func() bool { return database(data, root, s) }
	if toolchain.Clangd(s.ClangdPath) == "" {
		// No clangd: install LLVM's, unless the settings name one, which
		// is the user's to fix, or there is no build for this machine.
		a, ok := release.For(runtime.GOOS, runtime.GOARCH)
		if strings.TrimSpace(s.ClangdPath) != "" || !ok {
			_ = refuse(out, first, missing)
			return errors.New("clangd not found")
		}
		o.version = a.Version
		o.install = func(ctx context.Context, progress func(done, total int64)) error {
			_, err := release.Install(ctx, data, a, progress)
			return err
		}
	}
	return serve(in, out, first, o)
}

// database writes the workspace's compilation database when there is none
// yet: the backend writes it, but clangd may start first. It answers
// whether it wrote one, which clangd must start again to read.
func database(data, root string, s settings.Settings) bool {
	dir := settings.Folder(data, root)
	if _, err := os.Stat(filepath.Join(dir, compdb.Name)); err == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	ws, p, err := providers.Open(ctx, root, s)
	if err != nil {
		return false
	}
	_, changed, err := providers.Regenerate(ctx, p, ws, s, data)
	return err == nil && changed
}

// drivers are the compilers of the database, for --query-driver: clangd
// asks them for their own include folders (a cross gcc's, MinGW's). The
// backend writes them beside the database (compdb.DriversName), so clangd's
// start, which the editor waits only seconds for, never reads the database
// itself: Unreal's engine has tens of thousands of commands. A database an
// older version wrote has none until the backend writes it again, and the
// restart that follows gives them to clangd.
func drivers(dir string) []string {
	return compdb.ReadDrivers(dir)
}

// Args are clangd's arguments: the settings', and the user's own clangd
// arguments, which replace one of these they name again (clangd refuses a
// flag given twice).
func Args(s settings.Settings, dir string, drivers []string) []string {
	ours := []string{
		"--compile-commands-dir=" + dir,
		"--background-index",
		"--header-insertion=" + or(s.HeaderInsertion, "never"),
		// No dot or space before each completion's label: the editor's
		// list showed " value" for value.
		"--header-insertion-decorators=false",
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
