// Package lsp is python-host's lsp mode: the language server the editor
// sees is basedpyright and Ruff together. It answers the editor at once,
// installs the two if they are missing, sends each request to the one that
// serves it, merges what both say, and starts them again when asked
// (RestartMethod) or when one crashes.
package lsp

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"bmeditor-python/internal/frame"
	"bmeditor-python/internal/interp"
	"bmeditor-python/internal/proc"
	"bmeditor-python/internal/settings"
	"bmeditor-python/internal/tools"
)

// Run serves the editor on stdin and stdout.
func Run() error {
	in := bufio.NewReaderSize(os.Stdin, 64<<10)
	out := frame.NewWriter(os.Stdout)
	first, err := frame.Read(in)
	if err != nil {
		return err
	}
	data, err := settings.Data()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(data, 0o755); err != nil {
		return err
	}
	root := rootOf(first)
	o := options{log: os.Stderr}
	// Settings and the interpreter are read at each start, so a restart
	// takes new ones.
	o.config = func(ctx context.Context) config {
		c := config{Settings: settings.Load(data, root), Root: root}
		if i, err := interp.Pick(ctx, root, c.Interpreter); err == nil {
			c.Python = i.Path
		} else {
			fmt.Fprintln(os.Stderr, "python:", err)
		}
		return c
	}
	kit := func(c config) tools.Tools { return tools.Tools{Data: data, UVPath: c.UVPath} }
	o.installed = func(c config) bool { return kit(c).FindServers() != "" }
	o.servers = func(ctx context.Context, c config, progress tools.Progress) (servers, error) {
		dir, err := kit(c).Servers(ctx, progress)
		if err != nil {
			return servers{}, err
		}
		return servers{
			types: []string{tools.Bin(dir, "basedpyright-langserver"), "--stdio"},
			ruff:  tools.Bin(dir, "ruff"),
		}, nil
	}
	return serve(in, out, first, o)
}

// format runs Ruff's formatter over text, and its import sorting first
// when organize is set. The project's own Ruff settings apply to file.
func format(ctx context.Context, ruff, file, text string, organize bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 9*time.Second)
	defer cancel()
	run := func(in string, args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, ruff, append(args, "--stdin-filename", file, "-")...)
		if dir := filepath.Dir(file); dir != "." {
			cmd.Dir = dir
		}
		proc.Hide(cmd)
		cmd.Stdin = strings.NewReader(in)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			if s := strings.TrimSpace(stderr.String()); s != "" {
				err = errors.New(s)
			}
			return in, err
		}
		return stdout.String(), nil
	}
	if organize {
		sorted, err := run(text, "check", "--quiet", "--exit-zero", "--select", "I", "--fix")
		if err != nil {
			return text, err
		}
		text = sorted
	}
	return run(text, "format", "--quiet")
}

func uriPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" && len(p) > 2 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p)
}
