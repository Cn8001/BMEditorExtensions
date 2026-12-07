package lsp

import (
	"bytes"
	"encoding/json"
	"path"
	"strings"
)

const (
	kindFile   = 17
	kindFolder = 19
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
	n, ok := kind.(json.Number)
	if !ok {
		return false
	}
	k, err := n.Int64()
	return err == nil && (k == kindFile || k == kindFolder)
}

func setDetail(item map[string]any, detail string) {
	if d, _ := item["detail"].(string); d == "" {
		item["detail"] = detail
	}
}
