package lsp

import (
	"bytes"
	"encoding/json"
	"path"
	"slices"
	"strings"
)

const (
	kindText        = 1
	kindFunction    = 3
	kindConstructor = 4
	kindClass       = 7
	kindFile        = 17
	kindFolder      = 19
	kindStruct      = 22
)

// headerExts are the names an #include usually takes.
var headerExts = map[string]bool{".h": true, ".hh": true, ".hpp": true, ".hxx": true, ".h++": true, ".inl": true, ".ipp": true, ".tpp": true, ".inc": true}

// tidyCompletion reads clangd's answer to a completion and makes it read
// as the editor's lists should.
//
// The project's own names come before the system's: the editor orders by
// how well a name matches what was typed and, among names that match as
// well, by sortText, so clangd's ranking was lost and memcpy from
// <string.h> came before a function of the project. A name of a header
// found by its angle brackets, a system or compiler header, sorts after.
//
// clangd labels #include names with the closing quote or bracket
// (Actor.h", vector>), marks a folder as a file, and gives neither a
// detail, so the list showed names without a type; a header now says
// header and a folder says folder. What is inserted is left as clangd
// sent it.
//
// A macro has no detail either, and clangd gives it the kind of a function
// (UE_LOG) or of text (PLATFORM_WINDOWS): it says macro. The editor keeps a
// macro's parameters in what it inserts, UE_LOG(CategoryName, Verbosity,
// Format, ...) with Tab from one to the next, where a function's become an
// empty call: clangd shows no signature for a macro.
func tidyCompletion(body []byte) []byte {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return body
	}
	var items []any
	switch r := m["result"].(type) {
	case []any:
		items = r
	case map[string]any:
		items, _ = r["items"].([]any)
	}
	changed := false
	types := map[string]string{} // a type's sortText, by name
	for _, it := range items {
		item, ok := it.(map[string]any)
		if !ok {
			continue
		}
		if sort, ok := item["sortText"].(string); ok {
			group := "0"
			if fromSystem(item) {
				group = "1"
			}
			item["sortText"] = group + sort
			changed = true
			if isKind(item["kind"], kindClass, kindStruct) {
				types[nameOf(item)] = group + sort
			}
		}
		if d, _ := item["detail"].(string); d == "" && isKind(item["kind"], kindText, kindFunction) {
			// A macro: clangd gives every function its return type.
			item["detail"] = "macro"
			changed = true
		}
		if !isFile(item["kind"]) {
			continue
		}
		label, _ := item["label"].(string)
		name := strings.TrimRight(label, `">`)
		if name == "" {
			continue
		}
		if _, ok := item["insertText"]; !ok && item["textEdit"] == nil {
			item["insertText"] = label
		}
		item["label"] = name
		if strings.HasSuffix(name, "/") {
			item["kind"] = kindFolder
			setDetail(item, "folder")
		} else if headerExts[strings.ToLower(path.Ext(name))] || path.Ext(name) == "" {
			setDetail(item, "header") // <vector>: a standard header has no extension
		} else {
			setDetail(item, "file")
		}
		changed = true
	}
	// In an expression clangd offers a class and each of its constructors,
	// all named FString, and its ranking may put a constructor first: Enter
	// on FString then typed FString(). The type comes first, its
	// constructors right after it.
	for _, it := range items {
		item, ok := it.(map[string]any)
		if !ok || !isKind(item["kind"], kindConstructor) {
			continue
		}
		if sort, ok := types[nameOf(item)]; ok {
			own, _ := item["sortText"].(string)
			item["sortText"] = sort + "~" + own // clangd's order among them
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

// fromSystem is whether clangd says an item comes from a header included
// with angle brackets: "From <string.h>" heads its documentation, or
// "From `<string.h>`" in markdown.
func fromSystem(item map[string]any) bool {
	var doc string
	switch d := item["documentation"].(type) {
	case string:
		doc = d
	case map[string]any:
		doc, _ = d["value"].(string)
	}
	return strings.HasPrefix(doc, "From <") || strings.HasPrefix(doc, "From `<")
}

func isFile(kind any) bool {
	return isKind(kind, kindFile, kindFolder)
}

func isKind(kind any, kinds ...int64) bool {
	n, ok := kind.(json.Number)
	if !ok {
		return false
	}
	k, err := n.Int64()
	return err == nil && slices.Contains(kinds, k)
}

// nameOf is the name an item completes: its filterText, which clangd gives
// without the parameters its label has.
func nameOf(item map[string]any) string {
	if f, _ := item["filterText"].(string); f != "" {
		return f
	}
	label, _ := item["label"].(string)
	name, _, _ := strings.Cut(label, "(")
	return strings.TrimSpace(name)
}

// inLiteral is whether the cursor, after line (the text of its line before
// it), is inside a string or character literal other than an #include's
// name. clangd offers nothing there once it has parsed the file, but before
// that (an Unreal file's includes take it minutes) it answers from the
// file's words and its index, without the code around them, so "f in a
// string offered function names. Literals and comments that began on an
// earlier line are not seen: a raw string over lines, or a block comment.
// R"(...)" is a raw string in C++ only (c is false for a .c file): in C, R
// is a name and the quote opens an ordinary string.
func inLiteral(line string, c bool) bool {
	if d := strings.TrimLeft(line, " \t"); strings.HasPrefix(d, "#") {
		d = strings.TrimLeft(d[1:], " \t")
		for _, name := range []string{"include", "import", "embed"} {
			if strings.HasPrefix(d, name) {
				return false
			}
		}
		if strings.Contains(d, "__has_include") || strings.Contains(d, "__has_embed") {
			return false
		}
	}
	word := func(c byte) bool { return c == '_' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z' }
	for i := 0; i < len(line); {
		ch := line[i]
		switch {
		case ch == '/' && strings.HasPrefix(line[i:], "//"):
			return false
		case ch == '/' && strings.HasPrefix(line[i:], "/*"):
			end := strings.Index(line[i+2:], "*/")
			if end < 0 {
				return false
			}
			i += 2 + end + 2
		case ch >= '0' && ch <= '9' || ch == '.' && i+1 < len(line) && line[i+1] >= '0' && line[i+1] <= '9':
			// A number, with its digit separators (1'000) and exponent signs.
			for i++; i < len(line); i++ {
				d := line[i]
				if (d == '+' || d == '-') && strings.ContainsRune("eEpP", rune(line[i-1])) {
					continue
				}
				if !word(d) && d != '.' && d != '\'' {
					break
				}
			}
		case word(ch):
			start := i
			for i < len(line) && word(line[i]) {
				i++
			}
			if i < len(line) && line[i] == '"' && !c {
				switch line[start:i] {
				case "R", "LR", "uR", "UR", "u8R":
					// R"delim( ... )delim"
					open := strings.IndexByte(line[i+1:], '(')
					if open < 0 {
						return true
					}
					delim := line[i+1 : i+1+open]
					end := strings.Index(line[i+2+open:], ")"+delim+`"`)
					if end < 0 {
						return true
					}
					i += 2 + open + end + len(delim) + 2
				}
			}
		case ch == '"' || ch == '\'':
			for i++; ; i++ {
				if i >= len(line) {
					return true
				}
				if line[i] == '\\' {
					i++
					continue
				}
				if line[i] == ch {
					i++
					break
				}
			}
		default:
			i++
		}
	}
	return false
}

// inLiteral is whether a completion request's position is inside a
// literal of a document the relay holds: the relay answers it itself, with
// no items.
func (d docs) inLiteral(params json.RawMessage) bool {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position position `json:"position"`
	}
	if json.Unmarshal(params, &p) != nil {
		return false
	}
	cur, ok := d[p.TextDocument.URI]
	if !ok {
		return false
	}
	at := offset(cur.Text, p.Position)
	start := strings.LastIndexByte(cur.Text[:at], '\n') + 1
	return inLiteral(cur.Text[start:at], cur.Language == "c")
}

func setDetail(item map[string]any, detail string) {
	if d, _ := item["detail"].(string); d == "" {
		item["detail"] = detail
	}
}
