package msbuild

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// The Solution Explorer's New, Rename, Delete and Move change a project's
// .vcxproj and .vcxproj.filters as Visual Studio does, as text: what is
// not changed stays as it was written, its line ends, indentation and
// order, so the file's history shows only the change.

// ItemType is the item type Visual Studio gives a new file of path.
func ItemType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".c", ".cc", ".cpp", ".cxx", ".c++", ".ixx", ".cppm":
		return "ClCompile"
	case ".h", ".hh", ".hpp", ".hxx", ".h++", ".inl", ".ipp", ".tpp", ".inc":
		return "ClInclude"
	case ".rc":
		return "ResourceCompile"
	case ".natvis":
		return "Natvis"
	}
	return "None"
}

// AddFile adds file to project, under filter in its .filters file when
// it has one ("" is the project's top).
func AddFile(project, file, filter string) error {
	include := includeOf(project, file)
	typ := ItemType(file)
	if err := edit(project, func(t *text) {
		t.add(typ, fmt.Sprintf(`<%s Include="%s" />`, typ, escape(include)))
	}); err != nil {
		return err
	}
	return editFilters(project, func(t *text) {
		t.add(typ, filtered(t, typ, include, filter))
		if filter != "" {
			declare(t, filter)
		}
	})
}

// RemoveFiles takes the items of files, and of files under them when they
// are folders, out of project.
func RemoveFiles(project string, files ...string) error {
	dir := filepath.Dir(project)
	gone := func(include string) bool {
		path := resolve(dir, include)
		for _, f := range files {
			if under(path, f) {
				return true
			}
		}
		return false
	}
	drop := func(t *text) {
		for _, el := range t.backward() {
			if el.typ != "Filter" && gone(el.include) {
				t.remove(el)
			}
		}
	}
	if err := edit(project, drop); err != nil {
		return err
	}
	return editFilters(project, drop)
}

// MoveFiles changes the items of from, a file or a folder, to name it at
// to instead, after it moved on disk: a header renamed to a .cpp becomes
// ClCompile. A file keeps its filter.
func MoveFiles(project, from, to string) error {
	dir := filepath.Dir(project)
	moved := func(t *text) {
		for _, el := range t.backward() {
			path := resolve(dir, el.include)
			if el.typ == "Filter" || !under(path, from) {
				continue
			}
			now := to + path[len(from):]
			typ := el.typ
			if strings.EqualFold(path, from) && ItemType(from) != ItemType(to) {
				typ = ItemType(to)
			}
			t.retarget(el, typ, includeOf(project, now))
		}
	}
	if err := edit(project, moved); err != nil {
		return err
	}
	return editFilters(project, moved)
}

// SetFilter puts file under filter in the .filters file ("" is the
// project's top).
func SetFilter(project, file, filter string) error {
	dir := filepath.Dir(project)
	include := includeOf(project, file)
	typ := ItemType(file)
	return editFilters(project, func(t *text) {
		for _, el := range t.backward() {
			if el.typ != "Filter" && strings.EqualFold(resolve(dir, el.include), file) {
				typ, include = el.typ, unescape(el.include)
				t.remove(el)
			}
		}
		t.add(typ, filtered(t, typ, include, filter))
		if filter != "" {
			declare(t, filter)
		}
	})
}

// AddFilter declares filter, and the filters above it, in the .filters
// file.
func AddFilter(project, filter string) error {
	if _, err := os.Stat(project + ".filters"); err != nil {
		return fmt.Errorf("%s has no filters", filepath.Base(project))
	}
	return editFilters(project, func(t *text) { declare(t, filter) })
}

// RenameFilter names filter, and the filters and files under it, to
// instead: the same for a filter dragged under another.
func RenameFilter(project, filter, to string) error {
	return editFilters(project, func(t *text) {
		for _, el := range t.backward() {
			if el.typ == "Filter" {
				if rest, ok := underFilter(unescape(el.include), filter); ok {
					t.setInclude(el, to+rest)
				}
			}
		}
		t.body = filterValue.ReplaceAllStringFunc(t.body, func(m string) string {
			v := filterValue.FindStringSubmatch(m)
			if rest, ok := underFilter(unescape(strings.TrimSpace(v[2])), filter); ok {
				return v[1] + escape(to+rest) + v[3]
			}
			return m
		})
	})
}

// RemoveFilter takes filter, the filters under it and their files out of
// project; it answers the files, by absolute path.
func RemoveFilter(project, filter string) ([]string, error) {
	dir := filepath.Dir(project)
	data, err := os.ReadFile(project + ".filters")
	if err != nil {
		return nil, err
	}
	t := &text{body: string(data)}
	var files []string
	for _, el := range t.items() {
		if el.typ == "Filter" {
			continue
		}
		if v := filterValue.FindStringSubmatch(t.body[el.start:el.end]); v != nil {
			if _, ok := underFilter(unescape(strings.TrimSpace(v[2])), filter); ok {
				files = append(files, resolve(dir, el.include))
			}
		}
	}
	if err := RemoveFiles(project, files...); err != nil {
		return nil, err
	}
	err = editFilters(project, func(t *text) {
		for _, el := range t.backward() {
			if el.typ == "Filter" {
				if _, ok := underFilter(unescape(el.include), filter); ok {
					t.remove(el)
				}
			}
		}
	})
	return files, err
}

// underFilter is the part of name after filter when name is filter or a
// filter under it.
func underFilter(name, filter string) (string, bool) {
	if strings.EqualFold(name, filter) {
		return "", true
	}
	if len(name) > len(filter) && strings.EqualFold(name[:len(filter)], filter) && name[len(filter)] == '\\' {
		return name[len(filter):], true
	}
	return "", false
}

var filterValue = regexp.MustCompile(`(<Filter>)([^<]*)(</Filter>)`)

// filtered is the .filters file's element for an item under filter.
func filtered(t *text, typ, include, filter string) string {
	if filter == "" {
		return fmt.Sprintf(`<%s Include="%s" />`, typ, escape(include))
	}
	return fmt.Sprintf(`<%s Include="%s">%s%s<Filter>%s</Filter>%s%s</%s>`, typ, escape(include), t.nl, childIndent, escape(filter), t.nl, ownIndent, typ)
}

// childIndent marks where a child element's indentation goes, and
// ownIndent where the element's own goes before its end tag: add puts the
// item's indentation there, one step more for a child.
const (
	childIndent = "\x00"
	ownIndent   = "\x01"
)

// declare declares filter and the filters above it, those not declared yet.
func declare(t *text, filter string) {
	have := map[string]bool{}
	for _, el := range t.items() {
		if el.typ == "Filter" {
			have[strings.ToLower(unescape(el.include))] = true
		}
	}
	parts := strings.Split(filter, `\`)
	for i := range parts {
		name := strings.Join(parts[:i+1], `\`)
		if have[strings.ToLower(name)] {
			continue
		}
		have[strings.ToLower(name)] = true
		t.add("Filter", fmt.Sprintf(`<Filter Include="%s">%s%s<UniqueIdentifier>%s</UniqueIdentifier>%s%s</Filter>`, escape(name), t.nl, childIndent, guid(), t.nl, ownIndent))
	}
}

func guid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("{%08x-%04x-%04x-%04x-%012x}", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// includeOf is how project names path: relative to its folder, with
// backslashes, as Visual Studio writes it.
func includeOf(project, path string) string {
	if rel, err := filepath.Rel(filepath.Dir(project), path); err == nil {
		return strings.ReplaceAll(filepath.ToSlash(rel), "/", `\`)
	}
	return path
}

// resolve is the absolute path of an Include of a project in dir.
func resolve(dir, include string) string {
	p := native(unescape(strings.TrimSpace(include)))
	if !filepath.IsAbs(p) && !windowsAbs(p) {
		p = filepath.Join(dir, p)
	}
	return filepath.Clean(p)
}

// under is whether path is base or under it, in any case.
func under(path, base string) bool {
	if strings.EqualFold(path, base) {
		return true
	}
	return len(path) > len(base) && strings.EqualFold(path[:len(base)], base) && os.IsPathSeparator(path[len(base)])
}

var unescaper = strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")
var escaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")

func unescape(s string) string { return unescaper.Replace(s) }
func escape(s string) string   { return escaper.Replace(s) }

// edit changes path's text with change and writes it back when it
// changed.
func edit(path string, change func(*text)) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	t := &text{body: string(data), nl: "\n"}
	if strings.Contains(t.body, "\r\n") {
		t.nl = "\r\n"
	}
	change(t)
	if t.body == string(data) {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, []byte(t.body), info.Mode().Perm())
}

// editFilters is edit on the project's .filters file, when it has one.
func editFilters(project string, change func(*text)) error {
	err := edit(project+".filters", change)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// text is a project file being changed.
type text struct {
	body string
	nl   string // its line end
}

// element is an item: <Type Include="..." /> or <Type Include="...">...</Type>.
type element struct {
	typ, include string
	start, end   int // the element's bytes
}

var startTag = regexp.MustCompile(`<([A-Za-z_][\w.-]*)\s+Include="([^"]*)"[^>]*?(/?)>`)

// items are the file's items, in order; an Include with wildcards is
// not one of them, as it names no one file.
func (t *text) items() []element {
	var out []element
	for _, m := range startTag.FindAllStringSubmatchIndex(t.body, -1) {
		el := element{typ: t.body[m[2]:m[3]], include: t.body[m[4]:m[5]], start: m[0], end: m[1]}
		if m[6] == m[7] { // not self-closing: up to its own end tag
			close := strings.Index(t.body[m[1]:], "</"+el.typ+">")
			if close < 0 {
				continue
			}
			el.end = m[1] + close + len("</"+el.typ+">")
		}
		if strings.ContainsAny(el.include, "*?") || strings.Contains(el.include, "$(") || strings.Contains(el.include, "@(") {
			continue
		}
		out = append(out, el)
	}
	return out
}

// backward are the items last first: changing one leaves the offsets of
// those before it as they were.
func (t *text) backward() []element {
	items := t.items()
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	return items
}

// remove takes el out with its line, when it has the line to itself.
// Later elements' offsets go stale: callers go backward.
func (t *text) remove(el element) {
	start, end := el.start, el.end
	lineStart := strings.LastIndexByte(t.body[:start], '\n') + 1
	if strings.TrimSpace(t.body[lineStart:start]) == "" {
		rest := t.body[end:]
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 && strings.TrimSpace(rest[:nl]) == "" {
			start, end = lineStart, end+nl+1
		}
	}
	t.body = t.body[:start] + t.body[end:]
	t.cleanEmptyGroups()
}

// cleanEmptyGroups takes out item groups left with nothing in them.
func (t *text) cleanEmptyGroups() {
	t.body = emptyGroup.ReplaceAllString(t.body, "")
}

var emptyGroup = regexp.MustCompile(`(?m)^[ \t]*<ItemGroup>\s*</ItemGroup>[ \t]*\r?\n`)

// retarget names a different file in el, and gives it type.
func (t *text) retarget(el element, typ, include string) {
	s := t.body[el.start:el.end]
	if typ != el.typ {
		s = "<" + typ + s[1+len(el.typ):]
		if strings.HasSuffix(s, "</"+el.typ+">") {
			s = s[:len(s)-len(el.typ)-3] + "</" + typ + ">"
		}
	}
	s = strings.Replace(s, `Include="`+el.include+`"`, `Include="`+escape(include)+`"`, 1)
	t.body = t.body[:el.start] + s + t.body[el.end:]
}

// setInclude changes el's Include.
func (t *text) setInclude(el element, include string) {
	t.retarget(el, el.typ, include)
}

var groupTag = regexp.MustCompile(`(?s)([ \t]*)<ItemGroup(\s[^>]*)?>(.*?)</ItemGroup>`)

// add puts element, written on one line with childIndent where a child's
// indentation goes, at the end of the item group that has items of typ,
// or in a new item group after the last that has items.
func (t *text) add(typ, element string) {
	var target, last []int
	for _, m := range groupTag.FindAllStringSubmatchIndex(t.body, -1) {
		if m[4] >= 0 && strings.Contains(t.body[m[4]:m[5]], "Label=") {
			continue // ProjectConfigurations
		}
		inner := t.body[m[6]:m[7]]
		if !startTag.MatchString(inner) {
			continue
		}
		last = m
		if strings.Contains(inner, "<"+typ+" ") {
			target = m
		}
	}
	unit := "  "
	if target != nil {
		indent := t.body[target[2]:target[3]]
		itemIndent := indent + unit
		if m := startTag.FindStringIndex(t.body[target[6]:target[7]]); m != nil {
			at := target[6] + m[0]
			lineStart := strings.LastIndexByte(t.body[:at], '\n') + 1
			if w := t.body[lineStart:at]; strings.TrimSpace(w) == "" {
				itemIndent = w
				if len(w) > len(indent) && strings.HasPrefix(w, indent) {
					unit = w[len(indent):]
				}
			}
		}
		closeAt := target[7] // </ItemGroup>
		lineStart := strings.LastIndexByte(t.body[:closeAt], '\n') + 1
		text := itemIndent + indented(element, itemIndent, unit) + t.nl
		if strings.TrimSpace(t.body[lineStart:closeAt]) != "" { // the group's end shares a line
			lineStart, text = closeAt, t.nl+text+indent
		}
		t.body = t.body[:lineStart] + text + t.body[lineStart:]
		return
	}
	// A new group: after the last group with items, else before the
	// project's end.
	indent := "  "
	at := strings.LastIndex(t.body, "</Project>")
	if last != nil {
		indent = t.body[last[2]:last[3]]
		at = last[1]
		if nl := strings.IndexByte(t.body[at:], '\n'); nl >= 0 {
			at += nl + 1
		}
	} else if at >= 0 {
		at = strings.LastIndexByte(t.body[:at], '\n') + 1
	} else {
		at = len(t.body)
	}
	item := indent + unit
	group := indent + "<ItemGroup>" + t.nl + item + indented(element, item, unit) + t.nl + indent + "</ItemGroup>" + t.nl
	t.body = t.body[:at] + group + t.body[at:]
}

// indented is element with its children's and end tag's indentation.
func indented(element, own, unit string) string {
	return strings.NewReplacer(childIndent, own+unit, ownIndent, own).Replace(element)
}
