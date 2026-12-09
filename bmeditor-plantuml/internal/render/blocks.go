// Package render turns PlantUML text into SVG, through a PlantUML server:
// one the extension runs from plantuml.jar, or one the user names.
package render

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"regexp"
	"strings"
)

// Block is one diagram of a file, @startuml to @enduml, and the line it
// starts on, counted from 0.
type Block struct {
	Text string
	Line int
}

var (
	start = regexp.MustCompile(`^\s*@start\w+`)
	end   = regexp.MustCompile(`^\s*@end\w+`)
)

// Blocks splits a file into its diagrams. Text with no @start line is one
// diagram, as PlantUML takes it, and so is a last one left open.
func Blocks(text string) []Block {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []Block
	from := -1
	for i, l := range lines {
		switch {
		case from < 0 && start.MatchString(l):
			from = i
		case from >= 0 && end.MatchString(l):
			out = append(out, Block{Text: strings.Join(lines[from:i+1], "\n"), Line: from})
			from = -1
		}
	}
	if from >= 0 {
		out = append(out, Block{Text: strings.Join(lines[from:], "\n") + "\n@enduml", Line: from})
	}
	if len(out) == 0 && strings.TrimSpace(text) != "" {
		out = append(out, Block{Text: "@startuml\n" + strings.Join(lines, "\n") + "\n@enduml", Line: -1})
	}
	return out
}

// plantuml's base64 alphabet, in place of the standard one.
var encoding = base64.NewEncoding("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz-_").WithPadding(base64.NoPadding)

// Encode gives a diagram as a PlantUML server reads it in a URL: deflated,
// then in PlantUML's base64.
func Encode(text string) string {
	var b bytes.Buffer
	w, _ := flate.NewWriter(&b, flate.BestCompression)
	_, _ = w.Write([]byte(text))
	_ = w.Close()
	return encoding.EncodeToString(b.Bytes())
}
