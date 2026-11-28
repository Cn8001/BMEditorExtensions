// Command c-ls starts clangd with a compilation database made from the
// current project's C settings, then relays the language-server protocol.
package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"bmeditor-c/internal/cproject"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "c-ls:", err)
		os.Exit(1)
	}
}

func run() error {
	input := bufio.NewReader(os.Stdin)
	first, err := readFrame(input)
	if err != nil {
		return err
	}
	root := rootOf(first)
	if root == "" {
		_ = refuse(first, "Open a C project folder before starting clangd.")
		return errors.New("no workspace folder")
	}
	cfg, err := cproject.Load(root)
	if err != nil {
		_ = refuse(first, err.Error())
		return err
	}
	clangd, err := exec.LookPath("clangd")
	if err != nil {
		msg := "clangd is not installed. Install LLVM/clangd and restart BMEditor."
		_ = refuse(first, msg)
		return errors.New(msg)
	}
	dbDir, err := os.MkdirTemp("", "bmeditor-c-clangd-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dbDir)
	if err := writeCompilationDatabase(root, dbDir, cfg); err != nil {
		return err
	}

	cmd := exec.Command(clangd, "--background-index", "--compile-commands-dir="+dbDir)
	cmd.Dir = root
	cmd.Stderr = os.Stderr
	toServer, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	fromServer, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start clangd: %w", err)
	}
	relayed := make(chan struct{})
	go func() {
		relay(fromServer, os.Stdout)
		close(relayed)
	}()
	if err := writeFrame(toServer, first); err != nil {
		return err
	}
	go func() {
		_, _ = io.Copy(toServer, input)
		_ = toServer.Close()
	}()
	<-relayed
	return cmd.Wait()
}

func writeCompilationDatabase(root, dir string, cfg cproject.Config) error {
	sources, err := cproject.Sources(root)
	if err != nil {
		return fmt.Errorf("scan C sources for clangd: %w", err)
	}
	type command struct {
		Directory string   `json:"directory"`
		File      string   `json:"file"`
		Arguments []string `json:"arguments"`
	}
	database := make([]command, 0, len(sources))
	for _, source := range sources {
		args := []string{cfg.Compiler, "-x", "c"}
		for _, include := range cfg.IncludeDirs {
			path := include
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, filepath.FromSlash(path))
			}
			args = append(args, "-I", path)
		}
		for _, include := range cproject.CompilerIncludes(cfg.Compiler) {
			args = append(args, "-isystem", include)
		}
		args = append(args, cfg.CompilerArgs...)
		args = append(args, "-c", source, "-o", os.DevNull)
		database = append(database, command{Directory: root, File: source, Arguments: args})
	}
	data, err := json.MarshalIndent(database, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "compile_commands.json"), append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("write clangd compilation database: %w", err)
	}
	return nil
}

func relay(from io.Reader, to io.Writer) {
	r := bufio.NewReaderSize(from, 64<<10)
	for {
		body, err := readFrame(r)
		if err != nil {
			return
		}
		if writeFrame(to, body) != nil {
			return
		}
	}
}

func rootOf(body []byte) string {
	var req struct {
		Params struct {
			RootURI  string `json:"rootUri"`
			RootPath string `json:"rootPath"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &req) != nil {
		return ""
	}
	u, err := url.Parse(req.Params.RootURI)
	if err != nil || u.Scheme != "file" {
		return req.Params.RootPath
	}
	path := u.Path
	if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}

func refuse(first []byte, message string) error {
	var req struct {
		ID json.RawMessage `json:"id"`
	}
	_ = json.Unmarshal(first, &req)
	if len(req.ID) == 0 {
		return nil
	}
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      req.ID,
		"error":   map[string]any{"code": -32002, "message": message},
	})
	return writeFrame(os.Stdout, body)
}

func readFrame(r *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if name, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			length, err = strconv.Atoi(strings.TrimSpace(value))
			if err != nil {
				return nil, fmt.Errorf("bad Content-Length: %w", err)
			}
		}
	}
	if length < 0 {
		return nil, errors.New("language-server frame without Content-Length")
	}
	body := make([]byte, length)
	_, err := io.ReadFull(r, body)
	return body, err
}

func writeFrame(w io.Writer, body []byte) error {
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}
