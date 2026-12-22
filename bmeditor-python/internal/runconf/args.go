package runconf

import (
	"errors"
	"strings"
)

// Split splits arguments as a shell does: spaces separate, quotes join. A
// backslash escapes only a quote, a space or another backslash, so Windows
// paths stay as they are.
func Split(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	started := false
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == '\\' && quote != '\'' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\' || quote == 0 && (rs[i+1] == ' ' || rs[i+1] == '\'')):
			i++
			cur.WriteRune(rs[i])
			started = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, started = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if started {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("a quote in the arguments is not closed")
	}
	if started {
		out = append(out, cur.String())
	}
	return out, nil
}

// Dotenv reads a .env file: NAME=value lines, export and quotes allowed.
func Dotenv(text string) []string {
	var out []string
	for l := range strings.Lines(text) {
		l = strings.TrimPrefix(strings.TrimSpace(l), "export ")
		k, v, ok := strings.Cut(l, "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if !ok || k == "" || strings.HasPrefix(k, "#") {
			continue
		}
		if len(v) > 1 && (v[0] == '"' || v[0] == '\'') && strings.IndexByte(v[1:], v[0]) >= 0 {
			q := v[0]
			v = v[1 : 1+strings.IndexByte(v[1:], q)]
			if q == '"' {
				v = strings.NewReplacer(`\n`, "\n", `\t`, "\t").Replace(v)
			}
		} else if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		out = append(out, k+"="+v)
	}
	return out
}
