package lsp

import (
	"strings"
	"unicode/utf16"
)

type textEdit struct {
	Range   rng    `json:"range"`
	NewText string `json:"newText"`
}

// edits turn old into text, line by line, so the cursor and the folds of
// lines the formatter left alone stay where they are.
func edits(old, text string) []textEdit {
	out := []textEdit{}
	if old == text {
		return out
	}
	a, b := strings.SplitAfter(old, "\n"), strings.SplitAfter(text, "\n")
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	post := 0
	for post < len(a)-pre && post < len(b)-pre && a[len(a)-1-post] == b[len(b)-1-post] {
		post++
	}
	// pos is the start of old's line n; past the last, the text's end.
	pos := func(n int) position {
		if n < len(a) {
			return position{Line: n}
		}
		last := a[len(a)-1]
		return position{Line: len(a) - 1, Character: len(utf16.Encode([]rune(last)))}
	}
	add := func(a0, a1, b0, b1 int) {
		if a0 != a1 || b0 != b1 {
			out = append(out, textEdit{rng{pos(pre + a0), pos(pre + a1)}, strings.Join(b[pre+b0:pre+b1], "")})
		}
	}
	x, y := a[pre:len(a)-post], b[pre:len(b)-post]
	if len(x)*len(y) > 4_000_000 {
		add(0, len(x), 0, len(y))
		return out
	}
	// The longest common subsequence, from the end.
	w := len(y) + 1
	common := make([]int32, (len(x)+1)*w)
	for i := len(x) - 1; i >= 0; i-- {
		for j := len(y) - 1; j >= 0; j-- {
			if x[i] == y[j] {
				common[i*w+j] = common[(i+1)*w+j+1] + 1
			} else {
				common[i*w+j] = max(common[(i+1)*w+j], common[i*w+j+1])
			}
		}
	}
	i, j, i0, j0 := 0, 0, 0, 0
	for i < len(x) && j < len(y) {
		switch {
		case x[i] == y[j]:
			add(i0, i, j0, j)
			i, j = i+1, j+1
			i0, j0 = i, j
		case common[(i+1)*w+j] >= common[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	add(i0, len(x), j0, len(y))
	return out
}
