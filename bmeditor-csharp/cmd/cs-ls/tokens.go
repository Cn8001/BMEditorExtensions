package main

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"sync"
)

// standardTypes are the LSP's semantic token types for the names C#
// servers give their own: csharp-ls names a field, a constant and an event
// after Roslyn, the Roslyn server names every type "... name". The editor
// colours the standard types, so a field took no colour.
var standardTypes = map[string]string{
	"field":                 "property",
	"constant":              "enumMember", // read-only, coloured as a constant
	"event":                 "property",
	"delegate":              "class",
	"record":                "class",
	"class name":            "class",
	"record class name":     "class",
	"delegate name":         "class",
	"struct name":           "struct",
	"record struct name":    "struct",
	"interface name":        "interface",
	"enum name":             "enum",
	"enum member name":      "enumMember",
	"constant name":         "enumMember",
	"type parameter name":   "typeParameter",
	"field name":            "property",
	"property name":         "property",
	"event name":            "property",
	"method name":           "method",
	"extension method name": "method",
	"parameter name":        "parameter",
	"local name":            "variable",
	"namespace name":        "namespace",
}

// refreshPrefix starts the id of a refresh cs-ls asks the editor for; the
// editor's answer is cs-ls's, not the server's.
const refreshPrefix = "bmeditor-tokens-"

// colours makes the editor colour C# by the server once it can. A server
// answers semantic tokens with nothing while it loads the solution, which
// in a Unity project takes a while, and the editor asked only once, when
// the file opened: C# kept the grammar's colours until it was edited. The
// first diagnostics of a file say the server has it, and the editor is
// then asked to ask again.
type colours struct {
	mu        sync.Mutex
	initID    string          // the id of the editor's initialize
	refreshes bool            // the editor asks again when told to
	seen      map[string]bool // files with diagnostics
	n         int
}

func newColours(initialize []byte) *colours {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Params struct {
			Capabilities struct {
				Workspace struct {
					SemanticTokens struct {
						RefreshSupport bool `json:"refreshSupport"`
					} `json:"semanticTokens"`
				} `json:"workspace"`
			} `json:"capabilities"`
		} `json:"params"`
	}
	_ = json.Unmarshal(initialize, &m)
	return &colours{initID: string(m.ID), refreshes: m.Params.Capabilities.Workspace.SemanticTokens.RefreshSupport, seen: map[string]bool{}}
}

// fromServer is body as the editor should get it, and a message to send
// it after body, if any.
func (c *colours) fromServer(body []byte) ([]byte, []byte) {
	if c == nil {
		return body, nil
	}
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			URI string `json:"uri"`
		} `json:"params"`
	}
	if json.Unmarshal(body, &m) != nil {
		return body, nil
	}
	switch {
	case m.Method == "" && c.initID != "" && string(m.ID) == c.initID:
		return standardLegend(body), nil
	case m.Method == "textDocument/publishDiagnostics" && c.refreshes && m.Params.URI != "":
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.seen[m.Params.URI] {
			return body, nil
		}
		c.seen[m.Params.URI] = true
		c.n++
		refresh, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": refreshPrefix + strconv.Itoa(c.n), "method": "workspace/semanticTokens/refresh"})
		return body, refresh
	}
	return body, nil
}

// ours is whether body is the editor's answer to a refresh cs-ls asked
// for, which the server must not get.
func ours(body []byte) bool {
	var m struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if json.Unmarshal(body, &m) != nil || m.Method != "" {
		return false
	}
	id, err := strconv.Unquote(string(m.ID))
	return err == nil && strings.HasPrefix(id, refreshPrefix)
}

// standardLegend renames the server's own token types in its answer to
// initialize; body is unchanged when it has no legend.
func standardLegend(body []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return body
	}
	result, _ := m["result"].(map[string]any)
	caps, _ := result["capabilities"].(map[string]any)
	provider, _ := caps["semanticTokensProvider"].(map[string]any)
	legend, _ := provider["legend"].(map[string]any)
	types, _ := legend["tokenTypes"].([]any)
	changed := false
	for i, t := range types {
		if s, ok := t.(string); ok && standardTypes[s] != "" {
			types[i] = standardTypes[s]
			changed = true
		}
	}
	if !changed {
		return body
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}
