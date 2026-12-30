package core

import (
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"golang.org/x/net/html"
)

// Parsed documents stay outside the active tree and never start a navigation.
func (p *page) parseDocument(source, kind string) int {
	if len(source) > maxBody {
		panic(p.vm.NewTypeError("document exceeds 2 MiB"))
	}
	var doc *html.Node
	var err error
	if kind == "text/html" {
		doc, err = html.Parse(strings.NewReader(source))
	} else {
		doc, err = parseXML(source)
	}
	if err != nil {
		doc = &html.Node{Type: html.DocumentNode}
		failure := &html.Node{Type: html.ElementNode, Data: "parsererror", Namespace: "http://www.mozilla.org/newlayout/xml/parsererror.xml"}
		failure.AppendChild(&html.Node{Type: html.TextNode, Data: "Invalid XML"})
		doc.AppendChild(failure)
	}
	p.detachTemplates(doc)
	return p.id(doc)
}

func parseXML(source string) (*html.Node, error) {
	d := xml.NewDecoder(strings.NewReader(source))
	doc := &html.Node{Type: html.DocumentNode}
	parent := doc
	root, depth := false, 0
	invalid := errors.New("invalid XML document")
	for {
		token, err := d.Token()
		if err == io.EOF && root && parent == doc {
			return doc, nil
		}
		if err != nil {
			return nil, invalid
		}
		switch t := token.(type) {
		case xml.StartElement:
			if parent == doc && root || depth >= 512 {
				return nil, invalid
			}
			root = true
			depth++
			ns := t.Name.Space
			switch ns {
			case "":
				ns = "null"
			case "http://www.w3.org/1999/xhtml":
				ns = ""
			case "http://www.w3.org/2000/svg":
				ns = "svg"
			case "http://www.w3.org/1998/Math/MathML":
				ns = "math"
			}
			el := element(t.Name.Local)
			el.Namespace, el.Data = ns, t.Name.Local
			seen := make(map[xml.Name]bool, len(t.Attr))
			for _, a := range t.Attr {
				if seen[a.Name] {
					return nil, invalid
				}
				seen[a.Name] = true
				key := a.Name.Local
				switch a.Name.Space {
				case "xmlns":
					key = "xmlns:" + key
				case "http://www.w3.org/XML/1998/namespace":
					key = "xml:" + key
				case "http://www.w3.org/1999/xlink":
					key = "xlink:" + key
				}
				el.Attr = append(el.Attr, html.Attribute{Key: key, Val: a.Value})
			}
			parent.AppendChild(el)
			parent = el
		case xml.EndElement:
			parent = parent.Parent
			depth--
		case xml.CharData:
			if parent == doc {
				if len(strings.TrimSpace(string(t))) > 0 {
					return nil, invalid
				}
				continue
			}
			parent.AppendChild(&html.Node{Type: html.TextNode, Data: string(t)})
		case xml.Comment:
			parent.AppendChild(&html.Node{Type: html.CommentNode, Data: string(t)})
		}
	}
}
