package core

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func has(n *html.Node, key string) bool {
	return slices.ContainsFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func set(n *html.Node, key, value string) {
	for i, a := range n.Attr {
		if a.Key == key {
			n.Attr[i].Val = value
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: key, Val: value})
}

func remove(n *html.Node, key string) {
	n.Attr = slices.DeleteFunc(n.Attr, func(a html.Attribute) bool { return a.Key == key })
}

func element(tag string) *html.Node {
	tag = strings.ToLower(tag)
	return &html.Node{Type: html.ElementNode, Data: tag, DataAtom: atom.Lookup([]byte(tag))}
}

func textContent(n *html.Node) string {
	if n == nil {
		return ""
	}
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for child := range n.Descendants() {
		if child.Type == html.TextNode {
			b.WriteString(child.Data)
		}
	}
	return b.String()
}

func replaceChildren(n *html.Node, children ...*html.Node) {
	for n.FirstChild != nil {
		n.RemoveChild(n.FirstChild)
	}
	for _, c := range children {
		n.AppendChild(c)
	}
}

func closest(n *html.Node, tag string) *html.Node {
	for ; n != nil; n = n.Parent {
		if n.Type == html.ElementNode && n.Data == tag {
			return n
		}
	}
	return nil
}

func inputType(n *html.Node) string {
	t := strings.ToLower(attr(n, "type"))
	if t != "" {
		return t
	}
	if n.Data == "button" {
		return "submit"
	}
	return "text"
}

func disabled(n *html.Node) bool {
	if has(n, "disabled") {
		return true
	}
	for a := range n.Ancestors() {
		if (a.Data == "fieldset" || a.Data == "optgroup") && has(a, "disabled") {
			return true
		}
	}
	return false
}

func editable(n *html.Node) bool {
	if !has(n, "contenteditable") {
		return false
	}
	switch strings.ToLower(attr(n, "contenteditable")) {
	case "", "true", "plaintext-only":
		return true
	}
	return false
}

func (p *page) tabOrder() []int {
	var refs []int
	index := make(map[int]int)
	visible(p.doc, func(n *html.Node) {
		if n.Type != html.ElementNode || disabled(n) {
			return
		}
		order, err := strconv.Atoi(attr(n, "tabindex"))
		if err != nil {
			switch n.Data {
			case "input", "button", "select", "textarea":
			default:
				if !editable(n) && !(n.Data == "a" && has(n, "href")) {
					return
				}
			}
			order = 0
		}
		if order >= 0 {
			id := p.id(n)
			index[id] = order
			refs = append(refs, id)
		}
	})
	slices.SortStableFunc(refs, func(a, b int) int {
		if index[a] == 0 && index[b] != 0 {
			return 1
		}
		if index[a] != 0 && index[b] == 0 {
			return -1
		}
		return index[a] - index[b]
	})
	return refs
}
