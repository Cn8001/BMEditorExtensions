package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf16"
)

type lspPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type lspRange struct {
	Start lspPosition `json:"start"`
	End   lspPosition `json:"end"`
}

type lspContentChange struct {
	Range       *lspRange       `json:"range"`
	RangeLength json.RawMessage `json:"rangeLength,omitempty"`
	Text        string          `json:"text"`
}

func proxyServer(ctx context.Context, serverPath string) error {
	cmd := exec.CommandContext(ctx, serverPath)
	cmd.Stderr = os.Stderr
	serverIn, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	serverOut, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}

	outputDone := make(chan error, 1)
	go func() {
		_, err := io.Copy(os.Stdout, serverOut)
		outputDone <- err
	}()
	proxyErr := proxyLSP(os.Stdin, serverIn, ensureConfig)
	_ = serverIn.Close()
	outputErr := <-outputDone
	waitErr := cmd.Wait()
	if proxyErr != nil && !errors.Is(proxyErr, io.EOF) {
		return proxyErr
	}
	if outputErr != nil {
		return outputErr
	}
	if waitErr != nil && ctx.Err() == nil {
		return waitErr
	}
	return nil
}

// proxyLSP relays the editor's messages to asm-lsp. opened is called with
// the workspace root and the path of each assembly file the editor opens.
func proxyLSP(input io.Reader, output io.Writer, opened func(root, file string)) error {
	reader := bufio.NewReader(input)
	documents := make(map[string]string)
	root := ""
	for {
		body, err := readLSPMessage(reader)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if r := initializeRoot(body); r != "" {
			root = r
		}
		if file := openedFile(body); file != "" && opened != nil {
			opened(root, file)
		}
		body, err = normalizeLSPChange(body, documents)
		if err != nil {
			return err
		}
		if _, err := fmt.Fprintf(output, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
			return err
		}
		if _, err := output.Write(body); err != nil {
			return err
		}
	}
}

func readLSPMessage(reader *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimSpace(line)
		if line == "" {
			break
		}
		header := strings.SplitN(line, ":", 2)
		if len(header) == 2 && strings.EqualFold(strings.TrimSpace(header[0]), "Content-Length") {
			if _, err := fmt.Sscanf(strings.TrimSpace(header[1]), "%d", &length); err != nil {
				return nil, fmt.Errorf("invalid LSP Content-Length: %w", err)
			}
		}
	}
	if length < 0 || length > 64*1024*1024 {
		return nil, fmt.Errorf("invalid LSP message length %d", length)
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(reader, body); err != nil {
		return nil, err
	}
	return body, nil
}

func normalizeLSPChange(body []byte, documents map[string]string) ([]byte, error) {
	var message map[string]json.RawMessage
	if err := json.Unmarshal(body, &message); err != nil {
		return nil, err
	}
	var method string
	if err := json.Unmarshal(message["method"], &method); err != nil {
		return body, nil
	}
	params, ok := message["params"]
	if !ok {
		return body, nil
	}
	switch method {
	case "textDocument/didOpen":
		var event struct {
			TextDocument struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"textDocument"`
		}
		if err := json.Unmarshal(params, &event); err != nil {
			return nil, err
		}
		documents[event.TextDocument.URI] = event.TextDocument.Text
	case "textDocument/didClose":
		var event struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		}
		if err := json.Unmarshal(params, &event); err != nil {
			return nil, err
		}
		delete(documents, event.TextDocument.URI)
	case "textDocument/didChange":
		var event struct {
			TextDocument struct {
				URI     string          `json:"uri"`
				Version json.RawMessage `json:"version,omitempty"`
			} `json:"textDocument"`
			ContentChanges []lspContentChange `json:"contentChanges"`
		}
		if err := json.Unmarshal(params, &event); err != nil {
			return nil, err
		}
		current, found := documents[event.TextDocument.URI]
		if !found {
			return body, nil
		}
		for i := range event.ContentChanges {
			change := &event.ContentChanges[i]
			if change.Range == nil {
				change.Range = &lspRange{Start: lspPosition{}, End: endPosition(current)}
				current = change.Text
			} else {
				current = replaceRange(current, *change.Range, change.Text)
			}
		}
		documents[event.TextDocument.URI] = current
		encodedParams, err := json.Marshal(event)
		if err != nil {
			return nil, err
		}
		message["params"] = encodedParams
		return json.Marshal(message)
	}
	return body, nil
}

func endPosition(text string) lspPosition {
	line := strings.Count(text, "\n")
	start := strings.LastIndexByte(text, '\n') + 1
	lastLine := strings.TrimSuffix(text[start:], "\r")
	return lspPosition{Line: line, Character: len(utf16.Encode([]rune(lastLine)))}
}

func replaceRange(text string, r lspRange, replacement string) string {
	start := offsetAt(text, r.Start)
	end := offsetAt(text, r.End)
	if end < start {
		end = start
	}
	return text[:start] + replacement + text[end:]
}

func offsetAt(text string, pos lspPosition) int {
	lineStart := 0
	for line := 0; line < pos.Line; line++ {
		next := strings.IndexByte(text[lineStart:], '\n')
		if next < 0 {
			return len(text)
		}
		lineStart += next + 1
	}
	lineEnd := len(text)
	if next := strings.IndexByte(text[lineStart:], '\n'); next >= 0 {
		lineEnd = lineStart + next
	}
	if lineEnd > lineStart && text[lineEnd-1] == '\r' {
		lineEnd--
	}
	lineText := text[lineStart:lineEnd]
	units := 0
	for i, r := range lineText {
		if units >= pos.Character {
			return lineStart + i
		}
		units += len(utf16.Encode([]rune{r}))
	}
	return lineEnd
}

const configName = ".asm-lsp.toml"

const defaultConfig = "[default_config]\nassembler = \"nasm\"\ninstruction_set = \"x86-64\"\n"

// ensureConfig writes the project's .asm-lsp.toml, NASM x86-64, the first
// time an assembly file of the project is opened, unless it has one: a
// project without assembly never gets the file.
func ensureConfig(root, file string) {
	if root == "" || !within(root, file) {
		return
	}
	config := filepath.Join(root, configName)
	if _, err := os.Stat(config); !os.IsNotExist(err) {
		return
	}
	if err := os.WriteFile(config, []byte(defaultConfig), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "write", config+":", err)
	}
}

func within(root, file string) bool {
	rel, err := filepath.Rel(root, file)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel)
}

var assemblyExt = map[string]bool{".asm": true, ".nasm": true, ".s": true, ".S": true}

// openedFile is the path of the assembly file a didOpen opens, or "".
func openedFile(body []byte) string {
	var m struct {
		Method string `json:"method"`
		Params struct {
			TextDocument struct {
				URI string `json:"uri"`
			} `json:"textDocument"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &m) != nil || m.Method != "textDocument/didOpen" {
		return ""
	}
	path := uriPath(m.Params.TextDocument.URI)
	if !assemblyExt[filepath.Ext(path)] {
		return ""
	}
	return path
}

// initializeRoot is the workspace root an initialize request names, or "".
func initializeRoot(body []byte) string {
	var m struct {
		Method string `json:"method"`
		Params struct {
			RootURI          string `json:"rootUri"`
			RootPath         string `json:"rootPath"`
			WorkspaceFolders []struct {
				URI string `json:"uri"`
			} `json:"workspaceFolders"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &m) != nil || m.Method != "initialize" {
		return ""
	}
	switch {
	case m.Params.RootURI != "":
		return uriPath(m.Params.RootURI)
	case len(m.Params.WorkspaceFolders) > 0:
		return uriPath(m.Params.WorkspaceFolders[0].URI)
	}
	return m.Params.RootPath
}

func uriPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	path := u.Path
	if runtime.GOOS == "windows" && len(path) > 2 && path[0] == '/' && path[2] == ':' {
		path = path[1:]
	}
	return filepath.FromSlash(path)
}
