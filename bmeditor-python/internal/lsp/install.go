package lsp

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	"bmeditor-python/internal/reqs"
)

// InstallMethod is the notification that the user picked Install on an
// import: {module, package}, package "" when it is not known. The frontend
// installs it, as the Packages tab does.
const InstallMethod = "bmeditor/installPackage"

const installCommand = "bmeditor.python.install"

type wanted struct {
	Module  string `json:"module"`
	Package string `json:"package"`
}

var unresolved = regexp.MustCompile(`^Import "([\w.]+)" could not be resolved`)

// installs are the quick fixes for the imports a code action request is
// about that are not installed. A relative import is the project's own.
func installs(params json.RawMessage) []json.RawMessage {
	var p struct {
		Context struct {
			Only        []string          `json:"only"`
			Diagnostics []json.RawMessage `json:"diagnostics"`
		} `json:"context"`
	}
	if json.Unmarshal(params, &p) != nil || len(p.Context.Only) > 0 && !slices.Contains(p.Context.Only, "quickfix") {
		return nil
	}
	var out []json.RawMessage
	for _, raw := range p.Context.Diagnostics {
		var d struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &d) != nil || d.Code != "reportMissingImports" && d.Code != "reportMissingModuleSource" {
			continue
		}
		m := unresolved.FindStringSubmatch(d.Message)
		if m == nil || strings.HasPrefix(m[1], ".") {
			continue
		}
		w := wanted{Module: m[1], Package: reqs.PackageOf(m[1])}
		title := "Install " + w.Package
		if w.Package == "" {
			title = "Install a package for " + w.Module + "…"
		}
		b, _ := json.Marshal(map[string]any{
			"title": title, "kind": "quickfix", "isPreferred": w.Package != "", "diagnostics": []json.RawMessage{raw},
			"command": map[string]any{"title": title, "command": installCommand, "arguments": []any{w}},
		})
		out = append(out, b)
	}
	return out
}
