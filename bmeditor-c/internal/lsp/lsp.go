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
	o.launch = launch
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
// asks them for their own include folders (a cross gcc's, MinGW's).
func drivers(dir string) []string {
	path := filepath.Join(dir, compdb.Name)
	// clangd starts after this, and the editor waits only seconds for it:
	// a database too big to read at once (one an older version wrote with
	// Unreal's engine in it, of gigabytes) is left to clangd, until the
	// backend writes it again.
	if info, err := os.Stat(path); err != nil || info.Size() > maxDriversRead {
		return nil
	}
	cmds, err := compdb.Read(path)
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	// Each name is looked up once, a miss too: an Unreal solution's database
	// names clang-cl in each of its tens of thousands of commands, and on
	// Windows a lookup tries every folder of PATH with every PATHEXT, which
	// held clangd's start for minutes, past the editor's wait.
	found := map[string]string{}
	var out []string
	for _, c := range cmds {
		if len(c.Arguments) == 0 {
			continue
		}
		bin := c.Arguments[0]
		if !filepath.IsAbs(bin) {
			p, ok := found[bin]
			if !ok {
				p, _ = lookPath(bin) // "" when it is not found
				found[bin] = p
			}
			if p == "" {
				continue
			}
			bin = p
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

// lookPath finds a database's compiler named without a folder; a test
// counts its calls.
var lookPath = exec.LookPath

// maxDriversRead is the biggest database drivers reads.
const maxDriversRead = 32 << 20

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
