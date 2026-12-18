package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	kindText        = 1
	kindFunction    = 3
	kindConstructor = 4
	kindClass       = 7
	kindFile        = 17
	kindFolder      = 19
	kindConstant    = 21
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
// sent it, but for its closing quote or bracket when the line has it right
// after the cursor: the editor closes a quote as it is typed, and
// CoreMinimal.h" made #include "CoreMinimal.h"".
//
// A macro has no detail either, and clangd gives it the kind of a function
// (UE_LOG) or of text (PLATFORM_WINDOWS): it says macro. One without
// parameters is a constant, so it does not look like a plain word or like
// UE_LOG.
//
// c.word is the name typed so far. clangd's ranking puts long names it has
// little reason for above the one meant: for UE_LO it put
// UE_LOG_EXPAND_IS_FATAL_SetColor above UE_LOG, and for TEX twelve
// TEXTURE..._API macros above TEXT. Its score is weighed by how much of a
// name the word already is (see relevance), so a name nearly typed out comes
// first, and a variable of the function, which clangd scores far higher,
// stays on top.
//
// c.keep, when above 0, is how many items the editor gets: the relay asked
// clangd for more (see completionLimit), and the best of them by match and
// rank are kept.
//
// Every list says it is incomplete, as vscode-clangd makes it: the editor
// asks again as the word grows and shows clangd's ranking for it. clangd
// answers from what it has indexed so far, so in the first seconds after
// a file opens it said DrawDebug had one name, and that list stayed.
func tidyCompletion(body []byte, c completion) []byte {
	word, keep := c.word, c.keep
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var m map[string]any
	if dec.Decode(&m) != nil {
		return body
	}
	var list map[string]any
	switch r := m["result"].(type) {
	case []any:
		list = map[string]any{"items": r}
		m["result"] = list
	case map[string]any:
		list = r
	default:
		return body
	}
	items, _ := list["items"].([]any)
	list["isIncomplete"] = true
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
			sort = relevance(sort, nameOf(item), word)
			item["sortText"] = group + sort
			if isKind(item["kind"], kindClass, kindStruct) {
				types[nameOf(item)] = group + sort
			}
		}
		if d, _ := item["detail"].(string); d == "" && isKind(item["kind"], kindText, kindFunction) {
			// A macro: clangd gives every function its return type.
			item["detail"] = "macro"
			if isKind(item["kind"], kindText) {
				item["kind"] = kindConstant
			}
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
		if c.next == '"' || c.next == '>' {
			unclose(item, string(c.next))
		}
		if strings.HasSuffix(name, "/") {
			item["kind"] = kindFolder
			setDetail(item, "folder")
		} else if headerExts[strings.ToLower(path.Ext(name))] || path.Ext(name) == "" {
			setDetail(item, "header") // <vector>: a standard header has no extension
		} else {
			setDetail(item, "file")
		}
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
	if keep > 0 && len(items) > keep {
		list["items"] = best(items, word, keep)
	}
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// completion is a completion request clangd owes an answer.
type completion struct {
	word string // the name typed so far
	keep int    // how many items the editor gets; 0 is all
	next byte   // the character after the cursor, 0 at the line's end
}

// unclose drops closer from the end of what item inserts.
func unclose(item map[string]any, closer string) {
	if t, ok := item["insertText"].(string); ok {
		item["insertText"] = strings.TrimSuffix(t, closer)
	}
	if e, ok := item["textEdit"].(map[string]any); ok {
		if t, ok := e["newText"].(string); ok {
			e["newText"] = strings.TrimSuffix(t, closer)
		}
	}
}

// completionLimit is how many items to ask clangd for, for word: 0 leaves
// clangd's own limit, 100. clangd takes that many names from its index by
// the index's rough rank before it ranks them: in an actor's Tick,
// DrawDebug filled the hundred with FRigUnit_DrawDebug... structs and
// UDrawDebugLibrary, and DrawDebugSphere, which clangd ranks 15th, was not
// among them; Get had no GetWorld. A longer word matches fewer names, so it
// may ask for more: clangd took 80ms for a hundred, 140ms for 500 and
// 210ms for 1000 in Unreal's engine.
func completionLimit(word string) int {
	switch {
	case len(word) < 2:
		return 0
	case len(word) < 4:
		return 500
	}
	return 1000
}

// withLimit is a completion request asking clangd for limit items.
func withLimit(body []byte, limit int) []byte {
	var m map[string]json.RawMessage
	if json.Unmarshal(body, &m) != nil {
		return body
	}
	var p map[string]json.RawMessage
	if json.Unmarshal(m["params"], &p) != nil || p == nil {
		return body
	}
	p["limit"] = json.RawMessage(strconv.Itoa(limit))
	params, err := json.Marshal(p)
	if err != nil {
		return body
	}
	m["params"] = params
	out, err := json.Marshal(m)
	if err != nil {
		return body
	}
	return out
}

// best are the keep items the editor shows first: those that start with
// word, in its case and then in any case, then the rest, each by sortText,
// as the editor orders them.
func best(items []any, word string, keep int) []any {
	match := func(it any) int {
		item, _ := it.(map[string]any)
		name := nameOf(item)
		switch {
		case strings.HasPrefix(name, word):
			return 0
		case strings.HasPrefix(strings.ToLower(name), strings.ToLower(word)):
			return 1
		}
		return 2
	}
	sortOf := func(it any) string {
		item, _ := it.(map[string]any)
		s, _ := item["sortText"].(string)
		return s
	}
	sorted := slices.Clone(items)
	slices.SortStableFunc(sorted, func(a, b any) int {
		if c := match(a) - match(b); c != 0 {
			return c
		}
		return strings.Compare(sortOf(a), sortOf(b))
	})
	return sorted[:keep]
}

// relevance weighs clangd's score, which heads its sortText (the negated
// score as 8 hex digits, ordered as the float), by the square root of how
// much of name word is: 1 for the whole name. Without a word (after a dot or
// ::) clangd's order stays, and for one letter too: for c it would put cos
// above char and class.
func relevance(sort, name, word string) string {
	if len(word) < 2 || name == "" || len(sort) < 8 {
		return sort
	}
	enc, err := strconv.ParseUint(sort[:8], 16, 32)
	if err != nil {
		return sort
	}
	score := -decodeScore(uint32(enc))
	if !(score > 0) {
		return sort
	}
	covered := min(1, float64(len(word))/float64(len(name)))
	return fmt.Sprintf("%08x", encodeScore(-float32(float64(score)*math.Sqrt(covered)))) + sort[8:]
}

// encodeScore is clangd's encodeFloat: a float as an integer of the same
// order, negative floats below positive ones.
func encodeScore(f float32) uint32 {
	const top = 1 << 31
	u := math.Float32bits(f)
	if u&top != 0 {
		return -u
	}
	return u + top
}

func decodeScore(e uint32) float32 {
	const top = 1 << 31
	if e >= top {
		return math.Float32frombits(e - top)
	}
	return math.Float32frombits(-e)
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

// inDirectiveText is whether the cursor, after line, is past the name of a
// #pragma, #error or #warning. clangd offers nothing for a pragma, and
// before it has parsed the file it answers from its index without the line
// around the word: #pragma once offered std::once_flag, which Enter took.
// While the name is typed (#pra) clangd completes it.
func inDirectiveText(line string) bool {
	d := strings.TrimLeft(line, " \t")
	if !strings.HasPrefix(d, "#") {
		return false
	}
	d = strings.TrimLeft(d[1:], " \t")
	for _, name := range []string{"pragma", "error", "warning"} {
		if rest, ok := strings.CutPrefix(d, name); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t' || rest[0] == '(') {
			return true
		}
	}
	return false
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

// lineAround is the text before and after a request's position on its
// line, and whether the document is C (not C++), for a document the relay
// holds.
func (d docs) lineAround(params json.RawMessage) (before, after string, c bool) {
	var p struct {
		TextDocument struct {
			URI string `json:"uri"`
		} `json:"textDocument"`
		Position position `json:"position"`
	}
	if json.Unmarshal(params, &p) != nil {
		return "", "", false
	}
	cur, ok := d[p.TextDocument.URI]
	if !ok {
		return "", "", false
	}
	at := offset(cur.Text, p.Position)
	start := strings.LastIndexByte(cur.Text[:at], '\n') + 1
	end := strings.IndexByte(cur.Text[at:], '\n')
	if end < 0 {
		end = len(cur.Text) - at
	}
	return cur.Text[start:at], strings.TrimSuffix(cur.Text[at:at+end], "\r"), cur.Language == "c"
}

// typedWord is the name being typed at the end of line: what the list is
// filtered by.
func typedWord(line string) string {
	i := len(line)
	for i > 0 && isWordByte(line[i-1]) {
		i--
	}
	return line[i:]
}

func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c|0x20 >= 'a' && c|0x20 <= 'z' || c >= 0x80
}

func setDetail(item map[string]any, detail string) {
	if d, _ := item["detail"].(string); d == "" {
		item["detail"] = detail
	}
}
