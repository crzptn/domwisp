package core

import (
	"context"
	"errors"
	"iter"
	"maps"

	"golang.org/x/net/html"
)

// Query returns up to 50 visible matches in document order.
// Use [Session.Do] with Op "query" to page through more matches.
func (s *Session) Query(ctx context.Context, selector string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "query", Selector: selector})
}

// QueryWithin limits [Session.Query] to descendants of ref.
func (s *Session) QueryWithin(ctx context.Context, ref int, selector string) (Snapshot, error) {
	if ref <= 0 {
		return Snapshot{}, ErrTarget
	}
	return s.Do(ctx, Action{Op: "query", Ref: ref, Selector: selector})
}

// HTML returns filtered outer HTML for one element or the whole page when
// selector is empty. Form values, editable contents and scripts are omitted.
func (s *Session) HTML(ctx context.Context, selector string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "html", Selector: selector})
}

func (p *page) query(s Snapshot, a Action) (Snapshot, error) {
	match, err := compileSelector(a.Selector)
	if err != nil {
		return Snapshot{}, err
	}
	if s.Offset < 0 || s.Limit < 0 || s.Limit > 200 {
		return Snapshot{}, errors.New("query offset must be nonnegative and limit must be 0 to 200")
	}
	if s.Limit == 0 {
		s.Limit = 50
	}
	root := p.doc
	if a.Ref != 0 {
		root, err = p.target(Action{Op: "query", Ref: a.Ref})
		if err != nil {
			return Snapshot{}, err
		}
	}
	idx := p.selectorIndex(a.Selectors)
	s.Matches = []Element{}
	visible(root, func(n *html.Node) {
		if n == root || n.Type != html.ElementNode || !match(n) {
			return
		}
		s.TotalLength++
		if s.TotalLength <= s.Offset || len(s.Matches) >= s.Limit {
			return
		}
		s.Matches = append(s.Matches, Element{
			Ref: p.ref(n), Tag: n.Data, Selector: idx.selector(n),
			Text: visibleText(n, 200), Attributes: maps.Collect(p.attributes(n)),
		})
	})
	s.HasMore = s.TotalLength-s.Offset > s.Limit
	return s, nil
}

// attributes omits field values and arbitrary page data from query and HTML output.
func (p *page) attributes(n *html.Node) iter.Seq2[string, string] {
	return func(yield func(string, string) bool) {
		for _, a := range n.Attr {
			if a.Namespace != "" || len(a.Val) > 512 {
				continue
			}
			switch a.Key {
			case "id", "name", "class", "type", "role", "for", "title", "alt", "placeholder", "accept",
				"aria-label", "aria-labelledby", "aria-expanded", "aria-disabled", "aria-checked",
				"data-testid", "data-test", "contenteditable", "tabindex", "method":
			case "disabled", "readonly", "required", "multiple", "checked", "selected":
				a.Val = ""
			case "href", "action":
				u, err := p.url.Parse(a.Val)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
					continue
				}
				a.Val = safeURL(u)
			default:
				continue
			}
			if !yield(a.Key, a.Val) {
				return
			}
		}
	}
}

func (p *page) writeHTML(out *textWindow, n *html.Node) {
	switch n.Type {
	case html.TextNode:
		out.write(html.EscapeString(n.Data))
		return
	case html.ElementNode:
		if hidden(n) || !simpleName.MatchString(n.Data) {
			return
		}
		out.write("<" + n.Data)
		for key, value := range p.attributes(n) {
			out.write(" " + key + `="` + html.EscapeString(value) + `"`)
		}
		out.write(">")
		switch n.Data {
		case "area", "base", "br", "col", "embed", "hr", "img", "input", "link",
			"meta", "param", "source", "track", "wbr":
			return
		}
	case html.DocumentNode:
	default:
		return
	}
	if !privateContents(n) {
		for child := range n.ChildNodes() {
			p.writeHTML(out, child)
		}
	}
	if n.Type == html.ElementNode {
		out.write("</" + n.Data + ">")
	}
}
