package msbuild

import (
	"encoding/xml"
	"io"
	"os"
	"strings"
)

// node is an element of a project file, kept whole: MSBuild files are read
// in passes over the same elements.
type node struct {
	Name     string
	Attrs    map[string]string
	Children []*node
	Text     string
}

func (n *node) attr(name string) string { return n.Attrs[strings.ToLower(name)] }

// readXML reads a project file into its elements.
func readXML(path string) (*node, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return parseXML(f)
}

func parseXML(r io.Reader) (*node, error) {
	dec := xml.NewDecoder(r)
	dec.Strict = false
	root := &node{Name: "#document"}
	stack := []*node{root}
	// texts gathers each open element's text: the indentation between the
	// many items of an Unreal project's filters, joined with +=, took
	// seconds.
	texts := [][]byte{nil}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		top := stack[len(stack)-1]
		switch t := tok.(type) {
		case xml.StartElement:
			n := &node{Name: t.Name.Local, Attrs: map[string]string{}}
			for _, a := range t.Attr {
				n.Attrs[strings.ToLower(a.Name.Local)] = a.Value
			}
			top.Children = append(top.Children, n)
			stack = append(stack, n)
			texts = append(texts, nil)
		case xml.EndElement:
			if len(stack) > 1 {
				top.Text = string(texts[len(texts)-1])
				stack = stack[:len(stack)-1]
				texts = texts[:len(texts)-1]
			}
		case xml.CharData:
			texts[len(texts)-1] = append(texts[len(texts)-1], t...)
		}
	}
	for _, c := range root.Children {
		if c.Name == "Project" {
			return c, nil
		}
	}
	return &node{Name: "Project", Attrs: map[string]string{}}, nil
}
