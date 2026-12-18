package lsp

import (
	"encoding/json"
	"strings"
	"unicode/utf16"
)

// A macro's own parameters in the signature tooltip.
//
// clangd has no signature help for a macro. In DRAW_Vector( it showed the
// parameters of DrawDebugLine, the call the macro's body makes with the
// argument: clang completes an argument where the macro puts it. The relay
// finds the call the cursor is in, asks clangd's hover about its name
// beside the signature help, and when the hover shows a function-like
// macro's #define it answers with the macro's parameters itself.

// signing is a signature help request whose callee clangd is asked about.
type signing struct {
	editor  json.RawMessage // the editor's request id
	name    string          // the callee
	active  int             // the argument the cursor is in
	hovered bool            // clangd answered the hover
	macro   any             // the macro's signature help, when the callee is one
	held    []byte          // clangd's signature help, held until the hover's answer
}

// answer is clangd's answer to the signature help, or the macro's
// signature in its place.
func (s *signing) answer(clangd []byte) []byte {
	if s.macro == nil {
		return clangd
	}
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": s.editor, "result": s.macro})
	if err != nil {
		return clangd
	}
	return body
}

// call is the call the cursor is in.
type call struct {
	name   string
	at     position // the start of the name
	active int      // the argument the cursor is in, from 0
}

// callAt is the call around a request's position, in a document the relay
// holds.
func (d docs) callAt(params json.RawMessage) (string, call, bool) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position position `json:"position"`
	}
	if json.Unmarshal(params, &p) != nil {
		return "", call{}, false
	}
	cur, ok := d[p.TextDocument.URI]
	if !ok {
		return "", call{}, false
	}
	start, name, active, ok := findCall(cur.Text, offset(cur.Text, p.Position))
	if !ok {
		return "", call{}, false
	}
	return p.TextDocument.URI, call{name: name, at: positionOf(cur.Text, start), active: active}, true
}

// notCalls are the words a parenthesis follows that do not make a call.
var notCalls = map[string]bool{
	"if": true, "while": true, "for": true, "switch": true, "return": true, "sizeof": true, "alignof": true,
	"alignas": true, "decltype": true, "catch": true, "noexcept": true, "typeof": true, "__typeof__": true,
	"_Alignof": true, "_Generic": true, "static_assert": true, "_Static_assert": true, "defined": true,
}

// findCall finds the call text[:at] is inside: the start of its name, the
// name, and how many of its arguments come before at. A parenthesis that
// does not follow a name (or a name's template arguments) groups an argument, and the call is the one
// around it; a brace or bracket between ends the search. Strings, character
// literals and comments are skipped; the text read starts at most 8000
// bytes back, at a line's start.
func findCall(text string, at int) (int, string, int, bool) {
	from := max(0, at-8000)
	if from > 0 {
		from += strings.IndexByte(text[from:at], '\n') + 1
	}
	type open struct {
		pos    int
		ch     byte
		commas int
	}
	var stack []open
	for i := from; i < at; i++ {
		switch c := text[i]; {
		case c == '/' && i+1 < at && text[i+1] == '/':
			nl := strings.IndexByte(text[i:at], '\n')
			if nl < 0 {
				return 0, "", 0, false // in a comment
			}
			i += nl
		case c == '/' && i+1 < at && text[i+1] == '*':
			end := strings.Index(text[i+2:at], "*/")
			if end < 0 {
				return 0, "", 0, false
			}
			i += end + 3
		case c == '"' || c == '\'':
			j := i + 1
			for j < at && text[j] != c && text[j] != '\n' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			if j >= at {
				return 0, "", 0, false // in a literal
			}
			i = j
		case c == '(' || c == '[' || c == '{':
			stack = append(stack, open{pos: i, ch: c})
		case c == ')' || c == ']' || c == '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case c == ',':
			if len(stack) > 0 {
				stack[len(stack)-1].commas++
			}
		}
	}
	for k := len(stack) - 1; k >= 0; k-- {
		o := stack[k]
		if o.ch != '(' {
			return 0, "", 0, false
		}
		end := skipBlanks(text, o.pos)
		if end > 0 && text[end-1] == '>' { // SpawnActor<AActor>(: the template's arguments
			depth := 0
			for end > from {
				end--
				if text[end] == '>' {
					depth++
				} else if text[end] == '<' {
					if depth--; depth == 0 {
						break
					}
				} else if text[end] == ';' || text[end] == '{' || text[end] == '}' {
					break
				}
			}
			end = skipBlanks(text, end)
		}
		start := end
		for start > 0 && isWordByte(text[start-1]) {
			start--
		}
		if name := text[start:end]; name != "" && !(name[0] >= '0' && name[0] <= '9') {
			if notCalls[name] {
				return 0, "", 0, false
			}
			return start, name, o.commas, true
		}
	}
	return 0, "", 0, false
}

// skipBlanks is where the spaces and tabs before end start.
func skipBlanks(text string, end int) int {
	for end > 0 && (text[end-1] == ' ' || text[end-1] == '\t') {
		end--
	}
	return end
}

// positionOf is the position of a byte offset in text.
func positionOf(text string, off int) position {
	line := strings.Count(text[:off], "\n")
	start := strings.LastIndexByte(text[:off], '\n') + 1
	return position{Line: line, Character: len(utf16.Encode([]rune(text[start:off])))}
}

// hoverText is the text of a hover's answer, however clangd put it.
func hoverText(body []byte) string {
	var m struct {
		Result *struct {
			Contents json.RawMessage `json:"contents"`
		} `json:"result"`
	}
	if json.Unmarshal(body, &m) != nil || m.Result == nil {
		return ""
	}
	var markup struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(m.Result.Contents, &markup) == nil && markup.Value != "" {
		return markup.Value
	}
	var s string
	if json.Unmarshal(m.Result.Contents, &s) == nil {
		return s
	}
	var parts []json.RawMessage
	_ = json.Unmarshal(m.Result.Contents, &parts)
	var out []string
	for _, p := range parts {
		if json.Unmarshal(p, &s) == nil {
			out = append(out, s)
		} else if json.Unmarshal(p, &markup) == nil {
			out = append(out, markup.Value)
		}
	}
	return strings.Join(out, "\n")
}

// macroSignature is the signature help for name, from clangd's hover about
// it, when the hover shows it is a function-like macro: #define name( with
// the parenthesis right after the name, as C has it. active is the
// argument the cursor is in; past the last parameter, a variadic one
// (... or args...) stays active.
func macroSignature(hover []byte, name string, active int) (any, bool) {
	text := hoverText(hover)
	head := "#define " + name + "("
	i := strings.Index(text, head)
	if i < 0 {
		return nil, false
	}
	rest := text[i+len(head):]
	end := strings.IndexByte(rest, ')')
	if end < 0 {
		return nil, false
	}
	var params []string
	for _, p := range strings.Split(rest[:end], ",") {
		p = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(p, "\\\n", " "), "\n", " "))
		if p != "" {
			params = append(params, p)
		}
	}
	label := name + "("
	var infos []any
	for k, p := range params {
		if k > 0 {
			label += ", "
		}
		from := len(utf16.Encode([]rune(label)))
		label += p
		infos = append(infos, map[string]any{"label": []int{from, from + len(utf16.Encode([]rune(p)))}})
	}
	label += ")"
	if n := len(params); n > 0 && active >= n && strings.HasSuffix(params[n-1], "...") {
		active = n - 1
	}
	sig := map[string]any{"label": label, "parameters": infos, "documentation": "macro"}
	if len(params) > 0 {
		sig["activeParameter"] = active
	}
	return map[string]any{"signatures": []any{sig}, "activeSignature": 0, "activeParameter": active}, true
}
