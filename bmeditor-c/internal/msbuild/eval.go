package msbuild

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// props are MSBuild properties: names are case-insensitive.
type props map[string]string

func (p props) get(name string) string { return p[strings.ToLower(name)] }

func (p props) set(name, value string) { p[strings.ToLower(name)] = value }

func (p props) has(name string) bool {
	_, ok := p[strings.ToLower(name)]
	return ok
}

// setDefault sets a property the project has not.
func (p props) setDefault(name, value string) {
	if p.get(name) == "" {
		p.set(name, value)
	}
}

// expand fills in $(Name) from props, then the environment, as MSBuild
// does. A property function, $([System.IO.Path]::...), is beyond this
// reader and expands to nothing; @(Items) is left as it is. meta, when not
// nil, fills in %(Name) too: item metadata, which inherits from the item
// definition.
func (p props) expand(s string, meta func(string) string) string {
	if !strings.ContainsAny(s, "$%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c == '$' || (c == '%' && meta != nil)) && i+1 < len(s) && s[i+1] == '(' {
			end := closing(s, i+1)
			if end < 0 {
				b.WriteString(s[i:])
				break
			}
			inner := s[i+2 : end]
			i = end
			if c == '%' {
				b.WriteString(meta(inner))
				continue
			}
			if strings.HasPrefix(inner, "[") {
				continue // a property function
			}
			if v, ok := p[strings.ToLower(inner)]; ok {
				b.WriteString(v)
			} else if v, ok := os.LookupEnv(inner); ok {
				b.WriteString(v)
			}
			continue
		}
		b.WriteByte(c)
	}
	return b.String()
}

// closing is the index of the parenthesis that closes the one at open.
func closing(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// cond evaluates an MSBuild condition: comparisons of quoted strings
// (case-insensitive), and, or, !, parentheses, Exists() and
// HasTrailingSlash(). dir is the folder a relative path in Exists() is
// from. An empty condition is true; one this reader cannot parse is
// false, so a group it does not understand is left out rather than
// guessed.
func (p props) cond(c string, dir string) bool {
	c = strings.TrimSpace(c)
	if c == "" {
		return true
	}
	ps := &parser{toks: tokenize(c), p: p, dir: dir}
	v, ok := ps.or()
	if !ok || ps.i != len(ps.toks) {
		return false
	}
	return v
}

type token struct {
	kind string // str, word, op
	text string
}

func tokenize(s string) []token {
	var out []token
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			i++
		case c == '\'':
			end := strings.IndexByte(s[i+1:], '\'')
			if end < 0 {
				return append(out, token{"bad", s[i:]})
			}
			out = append(out, token{"str", s[i+1 : i+1+end]})
			i += end + 2
		case strings.HasPrefix(s[i:], "==") || strings.HasPrefix(s[i:], "!=") || strings.HasPrefix(s[i:], "<=") || strings.HasPrefix(s[i:], ">="):
			out = append(out, token{"op", s[i : i+2]})
			i += 2
		case strings.ContainsRune("!()<>,", rune(c)):
			out = append(out, token{"op", string(c)})
			i++
		case c == '$' && i+1 < len(s) && s[i+1] == '(':
			end := closing(s, i+1)
			if end < 0 {
				return append(out, token{"bad", s[i:]})
			}
			out = append(out, token{"str", s[i : end+1]})
			i = end + 1
		default:
			j := i
			for j < len(s) && (unicode.IsLetter(rune(s[j])) || unicode.IsDigit(rune(s[j])) || strings.ContainsRune("_.-:", rune(s[j]))) {
				j++
			}
			if j == i {
				return append(out, token{"bad", s[i:]})
			}
			out = append(out, token{"word", s[i:j]})
			i = j
		}
	}
	return out
}

type parser struct {
	toks []token
	i    int
	p    props
	dir  string
}

func (ps *parser) peek() token {
	if ps.i < len(ps.toks) {
		return ps.toks[ps.i]
	}
	return token{}
}

func (ps *parser) word(w string) bool {
	t := ps.peek()
	if t.kind == "word" && strings.EqualFold(t.text, w) {
		ps.i++
		return true
	}
	return false
}

func (ps *parser) op(o string) bool {
	t := ps.peek()
	if t.kind == "op" && t.text == o {
		ps.i++
		return true
	}
	return false
}

func (ps *parser) or() (bool, bool) {
	v, ok := ps.and()
	for ok && ps.word("or") {
		r, ok2 := ps.and()
		v, ok = v || r, ok2
	}
	return v, ok
}

func (ps *parser) and() (bool, bool) {
	v, ok := ps.unary()
	for ok && ps.word("and") {
		r, ok2 := ps.unary()
		v, ok = v && r, ok2
	}
	return v, ok
}

func (ps *parser) unary() (bool, bool) {
	if ps.op("!") {
		v, ok := ps.unary()
		return !v, ok
	}
	if ps.op("(") {
		v, ok := ps.or()
		if !ok || !ps.op(")") {
			return false, false
		}
		return v, true
	}
	return ps.comparison()
}

var comparisons = map[string]bool{"==": true, "!=": true, "<": true, ">": true, "<=": true, ">=": true}

func (ps *parser) comparison() (bool, bool) {
	left, isFunc, ok := ps.operand()
	if !ok {
		return false, false
	}
	t := ps.peek()
	if t.kind != "op" || !comparisons[t.text] {
		if isFunc {
			return left == "true", true
		}
		return strings.EqualFold(left, "true"), true
	}
	ps.i++
	right, _, ok := ps.operand()
	if !ok {
		return false, false
	}
	switch t.text {
	case "==":
		return strings.EqualFold(left, right), true
	case "!=":
		return !strings.EqualFold(left, right), true
	}
	a, errA := number(left)
	b, errB := number(right)
	if !errA || !errB {
		return false, false
	}
	switch t.text {
	case "<":
		return a < b, true
	case ">":
		return a > b, true
	case "<=":
		return a <= b, true
	}
	return a >= b, true
}

// operand is a string's expanded text, a word, or a function's result as
// "true" or "false".
func (ps *parser) operand() (string, bool, bool) {
	t := ps.peek()
	switch t.kind {
	case "str":
		ps.i++
		return ps.p.expand(t.text, nil), false, true
	case "word":
		ps.i++
		if ps.op("(") {
			arg := ""
			if a := ps.peek(); a.kind == "str" {
				arg = ps.p.expand(a.text, nil)
				ps.i++
			}
			if !ps.op(")") {
				return "", true, false
			}
			switch strings.ToLower(t.text) {
			case "exists":
				return boolText(exists(arg, ps.dir)), true, true
			case "hastrailingslash":
				return boolText(strings.HasSuffix(arg, `\`) || strings.HasSuffix(arg, "/")), true, true
			}
			return "false", true, true
		}
		return t.text, false, true
	}
	return "", false, false
}

func boolText(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func number(s string) (float64, bool) {
	var f float64
	var frac float64 = 0
	seen := false
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r >= '0' && r <= '9':
			seen = true
			if frac > 0 {
				f += float64(r-'0') * frac
				frac /= 10
			} else {
				f = f*10 + float64(r-'0')
			}
		case r == '.' && frac == 0:
			frac = 0.1
		default:
			return 0, false
		}
	}
	return f, seen
}

func exists(path, dir string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	path = native(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	_, err := os.Stat(path)
	return err == nil
}

// native turns a path as a project file writes it (backslashes) into this
// system's.
func native(p string) string {
	return filepath.FromSlash(strings.ReplaceAll(p, `\`, "/"))
}

// list splits a semicolon list, as MSBuild items and metadata hold them,
// leaving out empty parts.
func list(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ";") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
