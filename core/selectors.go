package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

var simpleName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_-]*$`)
var cssEscape = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

// selectorIndex counts hidden and visible elements across the document so
// selectors from a scoped snapshot still identify a single element.
type selectorIndex struct {
	tags  map[string]int
	attrs map[html.Attribute]int
}

var selectorKeys = []string{"id", "name", "data-testid", "data-test", "aria-label", "role"}

func (p *page) selectorIndex(enabled bool) *selectorIndex {
	if !enabled {
		return nil
	}
	idx := &selectorIndex{make(map[string]int), make(map[html.Attribute]int)}
	for n := range p.doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		idx.tags[n.Data]++
		for _, a := range n.Attr {
			if a.Val != "" && len(a.Val) <= 100 && slices.Contains(selectorKeys, a.Key) {
				idx.attrs[html.Attribute{Key: a.Key, Val: a.Val}]++
			}
		}
	}
	return idx
}

func (idx selectorIndex) unique(n *html.Node) string {
	for _, key := range selectorKeys {
		v := attr(n, key)
		if idx.attrs[html.Attribute{Key: key, Val: v}] != 1 || strings.IndexFunc(v, unicode.IsControl) >= 0 {
			continue
		}
		if key == "id" && simpleName.MatchString(v) {
			return "#" + v
		}
		return "[" + key + `="` + cssEscape.Replace(v) + `"]`
	}
	if idx.tags[n.Data] == 1 && simpleName.MatchString(n.Data) && strings.ToLower(n.Data) == n.Data {
		return n.Data
	}
	return ""
}

// selector falls back to child positions relative to a unique ancestor.
func (idx *selectorIndex) selector(n *html.Node) string {
	if idx == nil {
		return ""
	}
	var parts []string
	for node := n; node != nil && node.Type == html.ElementNode; node = node.Parent {
		if anchor := idx.unique(node); anchor != "" {
			parts = append(parts, anchor)
			break
		}
		position := 1
		for prev := node.PrevSibling; prev != nil; prev = prev.PrevSibling {
			if prev.Type == html.ElementNode {
				position++
			}
		}
		part := ":nth-child(" + strconv.Itoa(position) + ")"
		if simpleName.MatchString(node.Data) && strings.ToLower(node.Data) == node.Data {
			part = node.Data + part
		}
		parts = append(parts, part)
	}
	slices.Reverse(parts)
	selector := strings.Join(parts, " > ")
	if match, err := compileSelector(selector); err == nil && match(n) {
		return selector
	}
	return ""
}

func landmark(n *html.Node) bool {
	switch n.Data {
	case "header", "nav", "main", "article", "section", "aside", "footer", "form", "search":
		return true
	}
	switch attr(n, "role") {
	case "banner", "navigation", "main", "article", "region", "complementary", "contentinfo", "form", "search":
		return true
	}
	return false
}
