package core

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// Snapshot contains the page text and controls after an action.
type Snapshot struct {
	URL      string    `json:"url"`
	Status   int       `json:"status"`
	Title    string    `json:"title"`
	Text     string    `json:"text"`
	Controls []Control `json:"controls"`
	Warnings []string  `json:"warnings,omitempty"`
}

// Control identifies an interactive element for the lifetime of its document.
type Control struct {
	Ref      int      `json:"ref"`
	Kind     string   `json:"kind"`
	Label    string   `json:"label"`
	Href     string   `json:"href,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
	Checked  bool     `json:"checked,omitempty"`
	Options  []Option `json:"options,omitempty"`
}

// Option describes a dropdown choice. Use Value with [Session.Select].
type Option struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Selected bool   `json:"selected,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Find returns the only control matching a kind and label. Never guess which
// button should receive an action when multiple controls have the same name.
func (s Snapshot) Find(kind, label string) (int, error) {
	var ref int
	for _, control := range s.Controls {
		if control.Kind != kind || control.Label != label {
			continue
		}
		if ref != 0 {
			return 0, errors.New("ambiguous control")
		}
		ref = control.Ref
	}
	if ref == 0 {
		return 0, ErrTarget
	}
	return ref, nil
}

func hidden(n *html.Node) bool {
	switch n.Data {
	case "head", "script", "style", "template", "noscript":
		return true
	case "input":
		if inputType(n) == "hidden" {
			return true
		}
	}
	style := strings.ReplaceAll(strings.ToLower(attr(n, "style")), " ", "")
	return has(n, "hidden") || attr(n, "aria-hidden") == "true" ||
		strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden")
}

func visible(n *html.Node, visit func(*html.Node)) {
	if n.Type == html.ElementNode && hidden(n) {
		return
	}
	visit(n)
	if n.Type == html.ElementNode && (n.Data == "textarea" || editable(n)) {
		return
	}
	for child := range n.ChildNodes() {
		visible(child, visit)
	}
}

func compact(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	for i := range s {
		if i >= limit {
			return s[:i] + "…"
		}
	}
	return s
}
func visibleText(n *html.Node, limit int) string {
	var b strings.Builder
	visible(n, func(c *html.Node) {
		if c.Type == html.TextNode && b.Len() < limit*4 {
			b.WriteString(c.Data)
			b.WriteByte(' ')
		}
	})
	return compact(b.String(), limit)
}

func safeURL(u *url.URL) string {
	v := *u
	v.User = nil
	v.RawQuery = ""
	v.ForceQuery = false
	v.Fragment = ""
	v.RawFragment = ""
	return v.String()
}

var titleSelector = cascadia.MustCompile("title")

func (p *page) snapshot() Snapshot {
	s := Snapshot{
		URL: safeURL(p.url), Status: p.status, Title: compact(textContent(cascadia.Query(p.doc, titleSelector)), 256),
		Text: visibleText(p.doc, 16000), Controls: []Control{}, Warnings: slices.Clone(p.warnings),
	}
	labels := make(map[string]string)
	visible(p.doc, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "label" && attr(n, "for") != "" {
			labels[attr(n, "for")] = visibleText(n, 200)
		}
	})
	p.controls = make(map[int]*html.Node)
	visible(p.doc, func(n *html.Node) {
		if n.Type != html.ElementNode || len(s.Controls) >= 200 {
			return
		}
		c := Control{Kind: n.Data, Label: attr(n, "aria-label"), Disabled: disabled(n)}
		switch n.Data {
		case "a":
			if !has(n, "href") {
				return
			}
			c.Kind = "link"
			if u, err := p.url.Parse(attr(n, "href")); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
				c.Href = safeURL(u)
			}
		case "input":
			c.Kind = inputType(n)
			c.Checked = has(n, "checked")
			if c.Kind == "submit" && c.Label == "" {
				c.Label = attr(n, "value")
			}
		case "select":
			c.Options = options(n)
		case "button", "textarea":
		default:
			switch {
			case editable(n):
				c.Kind = "contenteditable"
			case attr(n, "role") == "button" || has(n, "onclick"):
				c.Kind = "button"
			default:
				return
			}
		}
		if c.Label == "" {
			c.Label = labels[attr(n, "id")]
		}
		if c.Label == "" {
			if label := closest(n, "label"); label != nil {
				c.Label = visibleText(label, 200)
			}
		}
		if c.Label == "" && n.Data != "select" {
			c.Label = visibleText(n, 200)
		}
		for _, key := range []string{"placeholder", "title", "name", "id"} {
			if c.Label == "" {
				c.Label = attr(n, key)
			}
		}
		c.Label = compact(c.Label, 200)
		c.Ref = p.id(n)
		p.controls[c.Ref] = n
		s.Controls = append(s.Controls, c)
	})
	return s
}
