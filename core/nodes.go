package core

import (
	"slices"

	"golang.org/x/net/html"
)

func isTemplate(n *html.Node) bool {
	return n.Type == html.ElementNode && n.Namespace == "" && n.Data == "template"
}

func (p *page) templateContent(n *html.Node) *html.Node {
	if p.templates == nil {
		p.templates = make(map[*html.Node]*html.Node)
		p.templateHosts = make(map[*html.Node]*html.Node)
	}
	if p.templates[n] == nil {
		p.templates[n] = &html.Node{Type: html.DocumentNode}
		p.templateHosts[p.templates[n]] = n
	}
	return p.templates[n]
}

// detachTemplates keeps inert template contents out of document queries and script loading.
func (p *page) detachTemplates(n *html.Node) {
	if isTemplate(n) {
		content := p.templateContent(n)
		for n.FirstChild != nil {
			child := n.FirstChild
			n.RemoveChild(child)
			content.AppendChild(child)
		}
		n = content
	}
	for child := range n.ChildNodes() {
		if child.FirstChild != nil {
			p.detachTemplates(child)
		}
	}
}

func (p *page) nodeType(id int) int {
	n := p.node(id)
	switch n.Type {
	case html.ElementNode:
		return 1
	case html.TextNode:
		return 3
	case html.CommentNode:
		return 8
	case html.DocumentNode:
		if n == p.doc {
			return 9
		}
		return 11 // DocumentFragment
	case html.DoctypeNode:
		return 10
	}
	return 0
}

func (p *page) childIDs(id int, elementsOnly bool) []int {
	ids := []int{}
	for n := range p.node(id).ChildNodes() {
		if !elementsOnly || n.Type == html.ElementNode {
			ids = append(ids, p.id(n))
		}
	}
	return ids
}

func (p *page) insertNode(parent, child, before int) {
	n, c := p.node(parent), p.node(child)
	if n.Type != html.ElementNode && n.Type != html.DocumentNode || c == p.doc {
		panic(p.vm.NewTypeError("invalid node hierarchy"))
	}
	var ref *html.Node
	if before != 0 {
		ref = p.node(before)
		if ref.Parent != n {
			panic(p.vm.NewTypeError("reference is not a child"))
		}
		if ref == c {
			return
		}
	}
	for a := n; a != nil; {
		if a == c {
			panic(p.vm.NewTypeError("DOM cycle"))
		}
		if a.Parent != nil {
			a = a.Parent
		} else {
			a = p.templateHosts[a]
		}
	}
	children := []*html.Node{c}
	if c.Type == html.DocumentNode {
		children = slices.Collect(c.ChildNodes())
	}
	// Validate the entire fragment before moving any of its children.
	hasRoot := false
	if n == p.doc {
		for item := range n.ChildNodes() {
			if item != c && item.Type == html.ElementNode {
				hasRoot = true
			}
		}
	}
	for _, item := range children {
		invalidRoot := item.Type == html.TextNode || item.Type == html.ElementNode && hasRoot
		if n == p.doc && invalidRoot || item.Type == html.DoctypeNode && n != p.doc {
			panic(p.vm.NewTypeError("invalid node hierarchy"))
		}
		if item.Type == html.ElementNode {
			hasRoot = true
		}
	}
	for _, item := range children {
		if item.Parent != nil {
			item.Parent.RemoveChild(item)
		}
		n.InsertBefore(item, ref)
		p.queueScript(item)
	}
}

func (p *page) removeNode(parent, child int) {
	n := p.node(child)
	if parent != 0 && n.Parent != p.node(parent) {
		panic(p.vm.NewTypeError("node is not a child"))
	}
	if n.Parent != nil {
		n.Parent.RemoveChild(n)
	}
}

func (p *page) setNodeText(id int, value string) {
	n := p.node(id)
	switch n.Type {
	case html.TextNode, html.CommentNode:
		n.Data = value
	case html.DocumentNode, html.ElementNode:
		if n != p.doc {
			replaceChildren(n)
			if value != "" {
				n.AppendChild(&html.Node{Type: html.TextNode, Data: value})
			}
		}
	}
}
