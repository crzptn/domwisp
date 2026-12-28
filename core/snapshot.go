package core

import (
	"cmp"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

const (
	maxSnapshotBytes = 16000
	maxControls      = 200
	maxLandmarks     = 50
)

func validateLimits(limit, controls, landmarks int) error {
	if limit < 1 || limit > maxSnapshotBytes {
		return errors.New("limit must be 0 to 16000")
	}
	if controls < 1 || controls > maxControls || landmarks < 1 || landmarks > maxLandmarks {
		return errors.New("controlsLimit must be 1 to 200 and landmarksLimit must be 1 to 50")
	}
	return nil
}

func (cfg SnapshotConfig) apply(a *Action) error {
	if !a.SelectorsSet && !a.Selectors {
		a.Selectors = cfg.Selectors
	}
	if a.Op == "query" {
		return nil
	}
	if a.Offset < 0 {
		return errors.New("offset must be nonnegative")
	}
	if a.Limit == 0 && !a.LimitSet {
		a.Limit = cfg.Limit
	}
	a.Limit = cmp.Or(a.Limit, maxSnapshotBytes)
	a.ControlsLimit = cmp.Or(a.ControlsLimit, cfg.ControlsLimit)
	a.LandmarksLimit = cmp.Or(a.LandmarksLimit, cfg.LandmarksLimit)
	return validateLimits(a.Limit, a.ControlsLimit, a.LandmarksLimit)
}

// Snapshot contains the page text and controls after an action.
// Offset, Limit and TotalLength count Unicode code points in Text or HTML,
// or matching elements for [Session.Query].
// When HasMore is true, request the next slice at Offset + Limit.
type Snapshot struct {
	URL             string    `json:"url"`
	Status          int       `json:"status"`
	Title           string    `json:"title"`
	Text            string    `json:"text"`
	HTML            string    `json:"html,omitempty"`
	ScrollX         float64   `json:"scrollX,omitempty"`
	ScrollY         float64   `json:"scrollY,omitempty"`
	Matches         []Element `json:"matches,omitzero"`
	Landmarks       []Element `json:"landmarks,omitempty"`
	Offset          int       `json:"offset"`
	Limit           int       `json:"limit"`
	HasMore         bool      `json:"hasMore"`
	TotalLength     int       `json:"totalLength"`
	Controls        []Control `json:"controls,omitzero"`
	PendingRequests int       `json:"pendingRequests,omitempty"`
	Warnings        []string  `json:"warnings,omitempty"`
}

// Element describes a landmark or a visible match from [Session.Query].
// Its Ref identifies the same node across snapshots and queries of this document.
type Element struct {
	Ref        int               `json:"ref"`
	Tag        string            `json:"tag"`
	Selector   string            `json:"selector,omitempty"`
	Text       string            `json:"text,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// Control identifies an interactive element for the lifetime of its document.
type Control struct {
	Ref      int      `json:"ref"`
	Selector string   `json:"selector,omitempty"`
	Kind     string   `json:"kind"`
	Label    string   `json:"label"`
	Href     string   `json:"href,omitempty"`
	Disabled bool     `json:"disabled,omitempty"`
	Checked  bool     `json:"checked,omitempty"`
	Multiple bool     `json:"multiple,omitempty"`
	Accept   string   `json:"accept,omitempty"`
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

func privateContents(n *html.Node) bool {
	return n.Type == html.ElementNode && (n.Data == "textarea" || editable(n))
}

func visible(n *html.Node, visit func(*html.Node)) {
	if n.Type == html.ElementNode && hidden(n) {
		return
	}
	visit(n)
	if privateContents(n) {
		return
	}
	for child := range n.ChildNodes() {
		visible(child, visit)
	}
}

// textWindow counts the full output while retaining only the requested slice.
type textWindow struct {
	*Snapshot
	text strings.Builder
}

func (s *textWindow) write(chunk string) {
	for _, r := range chunk {
		pos := s.TotalLength - s.Offset
		if pos >= 0 && pos < s.Limit {
			if s.text.Len()+utf8.RuneLen(r) > maxSnapshotBytes {
				s.Limit = pos
			} else {
				s.text.WriteRune(r)
			}
		}
		s.TotalLength++
	}
	s.HasMore = s.TotalLength-s.Offset > s.Limit
}

func (s *Snapshot) readText(root *html.Node) {
	out := textWindow{Snapshot: s}
	visible(root, func(n *html.Node) {
		if n.Type != html.TextNode {
			return
		}
		for word := range strings.FieldsSeq(n.Data) {
			if s.TotalLength > 0 {
				out.write(" ")
			}
			out.write(word)
		}
	})
	s.Text = out.text.String()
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

func (p *page) snapshot(a Action) (Snapshot, error) {
	s := Snapshot{
		URL: safeURL(p.url), Status: p.status, Title: compact(textContent(cascadia.Query(p.doc, titleSelector)), 256),
		Offset: a.Offset, Limit: a.Limit, Warnings: slices.Clone(p.warnings), PendingRequests: p.pendingCount(),
		ScrollX: p.scrollX, ScrollY: p.scrollY,
	}
	if a.Op == "query" {
		return p.query(s, a)
	}
	root := p.doc
	if a.Selector != "" || a.Ref != 0 {
		var err error
		root, err = p.target(a)
		if err != nil {
			return Snapshot{}, err
		}
	}
	if a.Op == "html" {
		out := textWindow{Snapshot: &s}
		p.writeHTML(&out, root)
		s.HTML = out.text.String()
		return s, nil
	}
	s.readText(root)
	s.Controls = []Control{}
	idx := p.selectorIndex(a.Selectors)
	labels := make(map[string]string)
	visible(root, func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "label" && attr(n, "for") != "" {
			labels[attr(n, "for")] = visibleText(n, 200)
		}
	})
	visible(root, func(n *html.Node) {
		if n.Type != html.ElementNode {
			return
		}
		if len(s.Landmarks) < a.LandmarksLimit && landmark(n) {
			s.Landmarks = append(s.Landmarks, Element{Ref: p.ref(n), Tag: n.Data, Selector: idx.selector(n)})
		}
		if len(s.Controls) >= a.ControlsLimit {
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
			if c.Kind == "file" {
				c.Multiple = has(n, "multiple")
				c.Accept = compact(attr(n, "accept"), 200)
			}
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
		c.Selector = idx.selector(n)
		c.Ref = p.ref(n)
		s.Controls = append(s.Controls, c)
	})
	return s, nil
}
