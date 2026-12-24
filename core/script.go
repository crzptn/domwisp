package core

import (
	"context"
	_ "embed"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"golang.org/x/net/html"
)

//go:embed platform.js
var platform string

// Goja programs are immutable and reusable across isolated runtimes.
var bindingsProgram = goja.MustCompile("platform.js", platform, false)

type page struct {
	s        *Session
	doc      *html.Node
	url      *url.URL
	status   int
	vm       *goja.Runtime
	dispatch goja.Callable
	ids      map[*html.Node]int
	nodes    map[int]*html.Node
	controls map[int]*html.Node
	warnings []string

	// Only set while executing a command.
	turn    *turn
	next    *request
	failure error
}

func newPage(s *Session, doc *html.Node, r *response) *page {
	vm := goja.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	vm.SetMaxCallStackSize(512)
	return &page{s: s, doc: doc, url: r.url, status: r.status, vm: vm, ids: make(map[*html.Node]int), nodes: make(map[int]*html.Node)}
}

func (p *page) id(n *html.Node) int {
	if n == nil {
		return 0
	}
	if id := p.ids[n]; id != 0 {
		return id
	}
	p.s.nextRef++
	id := p.s.nextRef
	p.ids[n] = id
	p.nodes[id] = n
	return id
}

func (p *page) node(id int) *html.Node {
	n := p.nodes[id]
	if n == nil {
		panic(p.vm.NewTypeError("invalid DOM node"))
	}
	return n
}

func (p *page) warn(msg string) {
	if !slices.Contains(p.warnings, msg) {
		p.warnings = append(p.warnings, msg)
	}
}

func (p *page) run(t *turn, a Action) error {
	p.turn, p.next, p.failure = t, nil, nil
	defer func() { p.turn = nil }()
	// Surface asynchronous script failures without exposing rejection data.
	unhandled := make(map[*goja.Promise]bool)
	p.vm.SetPromiseRejectionTracker(func(promise *goja.Promise, op goja.PromiseRejectionOperation) {
		if op == goja.PromiseRejectionReject {
			unhandled[promise] = true
		} else {
			delete(unhandled, promise)
		}
	})
	defer func() {
		p.vm.SetPromiseRejectionTracker(nil)
		if len(unhandled) > 0 {
			p.warn("unhandled promise rejection")
		}
	}()
	// Interrupt is the one VM operation allowed from another goroutine.
	// An interrupted document is discarded by Session.Do.
	stop := context.AfterFunc(t.ctx, func() { p.vm.Interrupt("deadline") })
	defer stop()
	switch a.Op {
	case "open":
		if err := p.initialize(); err != nil {
			return err
		}
	case "click", "fill":
		n := p.controls[a.Ref]
		if n == nil || disabled(n) {
			return ErrTarget
		}
		if a.Op == "fill" {
			if has(n, "readonly") || (n.Data != "textarea" && n.Data != "input") {
				return ErrTarget
			}
			if n.Data == "input" {
				switch inputType(n) {
				case "text", "email", "search", "url", "tel", "number", "password", "date", "time":
					set(n, "value", a.Value)
				default:
					return ErrTarget
				}
			} else {
				replaceChildren(n, &html.Node{Type: html.TextNode, Data: a.Value})
			}
		}
	case "wait":
		if a.MS < 0 || a.MS > 60000 {
			return errors.New("wait must be 0 to 60000 ms")
		}
	default:
		return errors.New("unknown action")
	}
	if p.next == nil && p.failure == nil {
		_, err := p.dispatch(goja.Undefined(), p.vm.ToValue(a.Op), p.vm.ToValue(a.Ref), p.vm.ToValue(a.MS))
		if err != nil {
			return errors.New("JavaScript event failed")
		}
	}
	return p.failure
}

func (p *page) initialize() error {
	factory, err := p.vm.RunProgram(bindingsProgram)
	if err != nil {
		return errors.New("cannot compile DOM bindings")
	}
	init, _ := goja.AssertFunction(factory)
	v, err := init(goja.Undefined(), p.vm.ToValue(p.bindings()), p.vm.ToValue(p.id(p.doc)), p.vm.ToValue(p.url.String()))
	if err != nil {
		return errors.New("cannot initialize DOM bindings")
	}
	p.dispatch, _ = goja.AssertFunction(v)
	for _, node := range cascadia.QueryAll(p.doc, cascadia.MustCompile("script")) {
		if p.turn.ctx.Err() != nil {
			return p.turn.ctx.Err()
		}
		if closest(node, "template") != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(attr(node, "type"))) {
		case "", "text/javascript", "application/javascript":
		case "module":
			p.warn("module scripts unsupported")
			continue
		default:
			continue
		}
		code := textContent(node)
		if has(node, "src") {
			src, err := p.url.Parse(attr(node, "src"))
			if err != nil {
				p.warn("invalid script URL")
				continue
			}
			resp, err := p.turn.load(get(src))
			if err != nil || resp.status < 200 || resp.status >= 300 {
				p.warn("external script blocked or unavailable")
				continue
			}
			code = resp.body
		}
		if _, err := p.vm.RunScript("page.js", code); err != nil {
			p.warn("page script failed")
		}
		if p.next != nil || p.failure != nil {
			break
		}
	}
	return nil
}

// The bridge only exchanges primitives and opaque node IDs. Never bind the
// session, HTTP client, jar, filesystem or Go DOM nodes into the runtime.
func (p *page) bindings() map[string]any {
	profile := p.s.pageProfile(p.url)
	return map[string]any{
		"storage":   profile.storage,
		"cookie":    func() string { return profile.documentCookie(p.url) },
		"setCookie": func(raw string) { profile.setDocumentCookie(p.url, raw) },
		"query": func(id int, selector string) []int {
			if len(selector) > 2048 {
				panic(p.vm.NewTypeError("selector too long"))
			}
			m, err := cascadia.Compile(selector)
			if err != nil {
				panic(p.vm.NewTypeError("invalid selector"))
			}
			ids := []int{}
			for _, n := range cascadia.QueryAll(p.node(id), m) {
				ids = append(ids, p.id(n))
			}
			return ids
		},
		"byID": func(key string) int {
			for n := range p.doc.Descendants() {
				if key != "" && n.Type == html.ElementNode && attr(n, "id") == key {
					return p.id(n)
				}
			}
			return 0
		},
		"parent": func(id int) int { return p.id(p.node(id).Parent) },
		"tag":    func(id int) string { return p.node(id).Data },
		"create": func(tag string) int { return p.id(element(tag)) },
		"children": func(id int) []int {
			ids := []int{}
			for n := range p.node(id).ChildNodes() {
				if n.Type == html.ElementNode {
					ids = append(ids, p.id(n))
				}
			}
			return ids
		},
		"insert": func(parent, child int, prepend bool) {
			n, c := p.node(parent), p.node(child)
			for a := n; a != nil; a = a.Parent {
				if a == c {
					panic(p.vm.NewTypeError("DOM cycle"))
				}
			}
			if c.Parent != nil {
				c.Parent.RemoveChild(c)
			}
			if prepend {
				n.InsertBefore(c, n.FirstChild)
			} else {
				n.AppendChild(c)
			}
		},
		"remove": func(id int) {
			n := p.node(id)
			if n.Parent != nil {
				n.Parent.RemoveChild(n)
			}
		},
		"get": func(id int, k string) any {
			n := p.node(id)
			if !has(n, k) {
				return nil
			}
			return attr(n, k)
		},
		"set":     func(id int, k, v string) { set(p.node(id), k, v) },
		"unset":   func(id int, k string) { remove(p.node(id), k) },
		"text":    func(id int) string { return textContent(p.node(id)) },
		"setText": func(id int, text string) { replaceChildren(p.node(id), &html.Node{Type: html.TextNode, Data: text}) },
		"markup": func(id int) string {
			var out strings.Builder
			for child := range p.node(id).ChildNodes() {
				_ = html.Render(&out, child)
			}
			return out.String()
		},
		"setMarkup": func(id int, src, position string) {
			n := p.node(id)
			var before *html.Node
			switch position {
			case "beforebegin":
				before, n = n, n.Parent
			case "afterend":
				before, n = n.NextSibling, n.Parent
			case "afterbegin":
				before = n.FirstChild
			case "beforeend", "replace":
			default:
				panic(p.vm.NewTypeError("invalid insertion position"))
			}
			if n == nil || n.Type != html.ElementNode {
				panic(p.vm.NewTypeError("missing insertion context"))
			}
			nodes, err := html.ParseFragment(strings.NewReader(src), n)
			if err != nil {
				panic(p.vm.NewTypeError("cannot parse fragment"))
			}
			if position == "replace" {
				replaceChildren(n, nodes...)
			} else {
				for _, child := range nodes {
					n.InsertBefore(child, before)
				}
			}
		},
		"resolve": func(raw string) string {
			u, err := p.url.Parse(raw)
			if err != nil {
				return ""
			}
			return u.String()
		},
		"navigate": func(raw string) {
			u, err := p.url.Parse(raw)
			if err != nil {
				p.failure = errors.New("invalid navigation URL")
				return
			}
			p.next = get(u)
		},
		"form": func(id int) int { return p.id(closest(p.node(id), "form")) },
		"submit": func(form, button int) {
			if err := p.submit(p.node(form), p.nodes[button]); err != nil {
				p.failure = err
			}
		},
		"fetch": func(raw, method, body, contentType, authorization, csrf string) any {
			u, err := p.url.Parse(raw)
			if err != nil {
				return nil
			}
			resp, err := p.turn.load(&request{
				target: u, method: strings.ToUpper(method), body: body,
				contentType: contentType, authorization: authorization, csrf: csrf,
			})
			if err != nil {
				p.warn("fetch blocked or failed")
				return nil
			}
			return map[string]any{"status": resp.status, "body": resp.body, "url": resp.url.String()}
		},
	}
}
