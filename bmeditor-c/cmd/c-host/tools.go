package main

import (
	"bytes"
	"context"
	"os/exec"
	"strings"

	"bmeditor-c/bmext/host"
	"bmeditor-c/internal/toolchain"
)

func registerTools(s *host.Server, st *state) {
	// regenerate writes the compilation database again: Regenerate
	// IntelliSense. changed says clangd should start again.
	s.Handle("regenerate", handler(s, func(ctx context.Context, root string, _ none) (any, error) {
		return st.open(ctx, s, root)
	}))

	// format runs clang-format on a file's text, for an editor that cannot
	// format through clangd.
	s.Handle("format", handler(s, func(ctx context.Context, root string, p struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}) (any, error) {
		set := st.settingsFor(s, root)
		bin := toolchain.ClangFormat(toolchain.Clangd(set.ClangdPath))
		if bin == "" {
			return nil, &host.Error{Code: "NO_FORMATTER", Message: "clang-format was not found. Install LLVM's clang-format."}
		}
		cmd := exec.CommandContext(ctx, bin, "--assume-filename="+p.Path)
		cmd.Dir = root
		cmd.Stdin = strings.NewReader(p.Text)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		if err := cmd.Run(); err != nil {
			return nil, &host.Error{Code: "FORMAT_FAILED", Message: strings.TrimSpace(errOut.String() + " " + err.Error())}
		}
		return map[string]string{"text": out.String()}, nil
	}))
}
