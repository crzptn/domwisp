package core

import (
	"context"
	"embed"
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/dop251/goja"
	"github.com/dop251/goja/parser"
	"golang.org/x/net/html"
)

//go:embed platform/*.js
var platform embed.FS

// Goja programs are immutable and reusable across isolated runtimes.
var bindingsProgram = compilePlatform()

// Load dependencies in order inside one closure. Page scripts can only see
// the browser globals we install, never the host bridge or action dispatcher.
func compilePlatform() *goja.Program {
	var src strings.Builder
	src.WriteString("(function (host, root, url) {\n")
	for _, file := range []string{
		"events.js", "dom.js", "url.js", "location.js", "storage.js", "screen.js",
		"timers.js", "fetch.js", "keyboard.js", "window.js",
	} {
		code, err := platform.ReadFile("platform/" + file)
		if err != nil {
			panic(err)
		}
		src.Write(code)
		src.WriteString("\n;\n")
	}
	src.WriteString("return dispatch\n})")
	return goja.MustCompile("platform.js", src.String(), false)
}

type page struct {
	s        *Session
	doc      *html.Node
	url      *url.URL
	status   int
	vm       *goja.Runtime
	dispatch goja.Callable
	ids      map[*html.Node]int
	nodes    map[int]*html.Node
	refs     map[int]*html.Node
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
	return &page{
		s: s, doc: doc, url: r.url, status: r.status, vm: vm,
		ids: make(map[*html.Node]int), nodes: make(map[int]*html.Node), refs: make(map[int]*html.Node),
	}
}

// ref exposes a node to the caller. IDs used only by page scripts stay private.
func (p *page) ref(n *html.Node) int {
	id := p.id(n)
	p.refs[id] = n
	return id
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

func (p *page) withTurn(t *turn, run func() error) error {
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
	stop := context.AfterFunc(t.ctx, func() { p.vm.Interrupt("deadline") })
	defer stop()
	err := run()
	if t.ctx.Err() != nil && t.session.page == p {
		t.session.page = nil // Discard the interrupted runtime.
		return t.ctx.Err()
	}
	if p.failure != nil {
		return p.failure
	}
	return err
}

func (p *page) run(t *turn, a Action) error {
	return p.withTurn(t, func() error { return p.act(a) })
}

func (p *page) act(a Action) error {
	switch a.Op {
	case "open":
		if err := p.initialize(); err != nil {
			return err
		}
	case "select":
		if err := selectOption(p.node(a.Ref), a.Value); err != nil {
			return err
		}
	case "fill":
		n := p.node(a.Ref)
		if has(n, "readonly") || attr(n, "aria-readonly") == "true" {
			return ErrTarget
		}
		switch {
		case n.Data == "input":
			switch inputType(n) {
			case "text", "email", "search", "url", "tel", "number", "password", "date", "time":
				set(n, "value", a.Value)
			default:
				return ErrTarget
			}
		case n.Data == "textarea" || editable(n):
			replaceChildren(n, &html.Node{Type: html.TextNode, Data: a.Value})
		default:
			return ErrTarget
		}
	case "press":
		if !validKey(a.Key) {
			return errors.New("invalid key or shortcut")
		}
	}
	if p.next == nil && p.failure == nil {
		_, err := p.dispatch(goja.Undefined(), p.vm.ToValue(a.Op), p.vm.ToValue(a.Ref), p.vm.ToValue(a.Key))
		if err != nil {
			return errors.New("JavaScript event failed")
		}
	}
	return nil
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
	b, screen, viewport := p.s.browser, p.s.screen, p.s.viewport
	return map[string]any{
		"userAgent": b.UserAgent, "platform": b.Platform,
		"language": b.Language, "languages": b.Languages,
		"cookieEnabled": !profile.cookiesDisabled,
		"screenWidth":   screen.Width, "screenHeight": screen.Height,
		"colorDepth": screen.ColorDepth, "devicePixelRatio": screen.DevicePixelRatio,
		"width": viewport.Width, "height": viewport.Height,
		"parseURL":   parseURL,
		"decodeForm": decodeForm,
		"encodeForm": encodeForm,
		"storage":    profile.storage,
		"cookie":     func() string { return profile.documentCookie(p.url) },
		"setCookie":  func(raw string) { profile.setDocumentCookie(p.url, raw) },
		"query": func(id int, selector string) []int {
			m, err := compileSelector(selector)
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
		"parent":   func(id int) int { return p.id(p.node(id).Parent) },
		"tag":      func(id int) string { return p.node(id).Data },
		"editable": func(id int) bool { return editable(p.node(id)) },
		"tabOrder": p.tabOrder,
		"disabled": func(id int) bool { return disabled(p.node(id)) },
		"selectedIndex": func(id int) int {
			return slices.IndexFunc(options(p.node(id)), func(o Option) bool { return o.Selected })
		},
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
		"navigate": func(raw string, replace bool) {
			u, err := p.url.Parse(raw)
			if err != nil {
				p.failure = errors.New("invalid navigation URL")
				return
			}
			p.next = get(u)
			p.next.replace = replace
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
