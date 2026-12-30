package core

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/base64"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/andybalholm/cascadia"
	"github.com/grafana/sobek"
	"github.com/grafana/sobek/parser"
	"golang.org/x/net/html"
)

//go:embed platform/*.js platform/third_party/*.js
var platform embed.FS

// Sobek programs are immutable and reusable across isolated runtimes.
var bindingsProgram = compilePlatform()

// Load dependencies in order inside one closure. Page scripts can only see
// the browser globals we install, never the host bridge or action dispatcher.
func compilePlatform() *sobek.Program {
	var src strings.Builder
	src.WriteString("(function (host, root, url) {\n")
	for _, file := range []string{
		"events.js", "mutations.js", "nodes.js", "attributes.js", "style.js", "dom.js",
		"selection.js", "traversal.js", "xml.js", "custom_elements.js", "resize.js", "url.js", "location.js", "storage.js", "screen.js",
		"timers.js", "animations.js", "performance.js", "crypto.js", "formdata.js", "structured_clone.js", "messaging.js", "history.js", "abort.js",
		"indexeddb.js", "idb_store.js", "third_party/web-streams-polyfill.js", "encoding.js",
		"intl.js", "intl_number.js", "intl_datetime.js", "relative_time.js",
		"headers.js", "fetch.js", "xhr.js", "websocket.js", "eventsource.js", "keyboard.js", "scroll.js", "window.js",
	} {
		code, err := platform.ReadFile("platform/" + file)
		if err != nil {
			panic(err)
		}
		src.Write(code)
		src.WriteString("\n;\n")
	}
	src.WriteString("return dispatch\n})")
	return sobek.MustCompile("platform.js", src.String(), false)
}

type page struct {
	scrollX, scrollY float64
	history          history
	clock            pageClock
	pending          map[int]pendingRequest
	sockets          map[int]pageSocket
	sources          map[int]pageSource
	results          chan networkResult
	requestID        int
	imports          importMap
	modules          map[string]*moduleFile
	moduleURLs       map[sobek.ModuleRecord]*url.URL
	importsStarted   map[sobek.ModuleRecord]bool
	startedScripts   map[*html.Node]bool
	scriptQueue      []*html.Node
	downloads        map[*html.Node]scriptDownload
	currentScript    *html.Node
	s                *Session
	doc              *html.Node
	url              *url.URL
	status           int
	vm               *sobek.Runtime
	diagnostics      diagnostics
	dispatch         sobek.Callable
	ids              map[*html.Node]int
	nodes            map[int]*html.Node
	refs             map[int]*html.Node
	templates        map[*html.Node]*html.Node
	templateHosts    map[*html.Node]*html.Node
	files            map[*html.Node][]formField
	warnings         []string

	// Current script execution, including callbacks between commands.
	turn    *turn
	next    *request
	failure error
}

func newPage(s *Session, doc *html.Node, r *response) *page {
	vm := sobek.New()
	vm.SetParserOptions(parser.WithDisableSourceMaps)
	vm.SetMaxCallStackSize(2048)
	p := &page{
		clock:          pageClock{started: time.Now(), real: s.loop.real, timers: make(map[int]pageTimer)},
		startedScripts: make(map[*html.Node]bool),
		sockets:        make(map[int]pageSocket),
		sources:        make(map[int]pageSource),
		pending:        make(map[int]pendingRequest), results: make(chan networkResult),
		s: s, doc: doc, url: r.url, status: r.status, vm: vm,
		diagnostics: newDiagnostics(vm),
		ids:         make(map[*html.Node]int), nodes: make(map[int]*html.Node), refs: make(map[int]*html.Node),
	}
	vm.SetTimeSource(func() time.Time { return p.clock.started.Add(p.clock.now()) })
	p.detachTemplates(doc)
	p.initModules()
	return p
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
	if len(p.warnings) < maxWarnings && !slices.Contains(p.warnings, msg) {
		p.warnings = append(p.warnings, msg)
	}
}

func (p *page) withTurn(t *turn, run func() error) error {
	p.turn, p.next, p.failure = t, nil, nil
	defer func() { p.turn = nil }()
	defer p.releaseScriptDownloads()
	p.diagnostics.unhandled = make(map[*sobek.Promise]bool)
	p.vm.SetPromiseRejectionTracker(p.diagnostics.track)
	interrupted := make(chan struct{})
	stop := context.AfterFunc(t.ctx, func() {
		p.vm.Interrupt("deadline")
		close(interrupted)
	})
	defer func() {
		if !stop() {
			<-interrupted
			p.vm.ClearInterrupt()
		}
	}()
	defer func() {
		p.vm.SetPromiseRejectionTracker(nil)
		p.diagnostics.rejections = nil
		p.diagnostics.unhandled = nil
	}()
	err := run()
	prefetched := 0
	// Return through Sobek between tasks so promise callbacks run first.
	for steps := 0; err == nil && t.ctx.Err() == nil && p.dispatch != nil && p.next == nil && p.failure == nil; steps++ {
		if steps >= 1000 {
			return errors.New("page task limit reached")
		}
		if len(p.diagnostics.rejections) > 0 {
			err = p.notifyRejections()
			continue
		}
		if len(p.scriptQueue) > 0 {
			if prefetched == 0 {
				prefetched = len(p.scriptQueue)
				if prefetched > 1 {
					p.prefetchScripts(p.scriptQueue)
				}
			}
			prefetched--
			script := p.scriptQueue[0]
			p.scriptQueue = p.scriptQueue[1:]
			err = p.runScript(script)
			continue
		}
		var result sobek.Value
		result, err = p.dispatch(sobek.Undefined(), p.vm.ToValue("task"))
		if err != nil {
			err = p.scriptError("JavaScript task failed", err)
			break
		}
		if !result.ToBoolean() {
			break
		}
	}
	if t.ctx.Err() != nil && t.session.page == p {
		p.cancelRequests()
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

func (p *page) scrollStep(t *turn, ref int, a Action) (bool, error) {
	var moved bool
	err := p.withTurn(t, func() error {
		v, err := p.dispatch(sobek.Undefined(), p.vm.ToValue("scroll"), p.vm.ToValue(ref), p.vm.ToValue(a.Direction), p.vm.ToValue(a.Amount))
		if err != nil {
			return p.scriptError("JavaScript scroll failed", err)
		}
		moved = v.ToBoolean()
		return nil
	})
	return moved, err
}

func (p *page) act(a Action) error {
	var arg any = a.Key
	switch a.Op {
	case "open":
		if err := p.initialize(); err != nil {
			return err
		}
	case "select":
		if err := selectOption(p.node(a.Ref), a.Value); err != nil {
			return err
		}
	case "upload":
		n := p.node(a.Ref)
		if err := p.selectFiles(n, a); err != nil {
			return err
		}
		files := make([]map[string]any, len(p.files[n]))
		for i, f := range p.files[n] {
			files[i] = map[string]any{"name": f.Filename, "type": f.Type, "data": p.vm.NewArrayBuffer(f.Data)}
		}
		arg = files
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
		case editable(n):
			arg = a.Value
		case n.Data == "textarea":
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
		_, err := p.dispatch(sobek.Undefined(), p.vm.ToValue(a.Op), p.vm.ToValue(a.Ref), p.vm.ToValue(arg))
		if err != nil {
			return p.scriptError("JavaScript event failed", err)
		}
	}
	return nil
}

func (p *page) initialize() error {
	factory, err := p.vm.RunProgram(bindingsProgram)
	if err != nil {
		return errors.New("cannot compile DOM bindings")
	}
	init, _ := sobek.AssertFunction(factory)
	v, err := init(sobek.Undefined(), p.vm.ToValue(p.bindings()), p.vm.ToValue(p.id(p.doc)), p.vm.ToValue(p.url.String()))
	if err != nil {
		return errors.New("cannot initialize DOM bindings")
	}
	p.dispatch, _ = sobek.AssertFunction(v)
	var deferred []*html.Node
	nodes := cascadia.QueryAll(p.doc, cascadia.MustCompile("script"))
	p.prefetchScripts(nodes)
	for _, node := range nodes {
		if !has(node, "async") && (isModule(node) || (has(node, "defer") && has(node, "src"))) {
			deferred = append(deferred, node)
			continue
		}
		if p.turn.ctx.Err() != nil {
			return p.turn.ctx.Err()
		}
		if err := p.runScript(node); err != nil {
			return err
		}
		if p.next != nil || p.failure != nil {
			return nil
		}
	}
	if _, err := p.dispatch(sobek.Undefined(), p.vm.ToValue("interactive")); err != nil {
		return errors.New("cannot set document ready state")
	}
	for _, node := range deferred {
		if err := p.runScript(node); err != nil {
			return err
		}
		if p.next != nil || p.failure != nil {
			return nil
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
		"locale": parseLocale, "collator": newCollator,
		"numberSymbols": numberSymbols, "timeZone": timeZone,
		"cookieEnabled": !profile.cookiesDisabled,
		"screenWidth":   screen.Width, "screenHeight": screen.Height,
		"colorDepth": screen.ColorDepth, "devicePixelRatio": screen.DevicePixelRatio,
		"width": viewport.Width, "height": viewport.Height,
		"parseURL":      parseURL,
		"parseDocument": p.parseDocument,
		"decodeForm":    decodeForm,
		"encodeForm":    encodeForm,
		"storage":       profile.storage,
		"database":      profile.database,
		"reportError": func(value sobek.Value) {
			p.warn(p.describeJS("JavaScript callback failed", value))
		},
		"cookie":    func() string { return profile.documentCookie(p.url) },
		"setCookie": func(raw string) { profile.setDocumentCookie(p.url, raw) },
		"matches": func(id int, selector string) bool {
			m, err := compileSelector(selector)
			if err != nil {
				panic(p.vm.NewTypeError("invalid selector"))
			}
			return m(p.node(id))
		},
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
		"byID": func(id int, key string) int {
			for n := range p.node(id).Descendants() {
				if key != "" && n.Type == html.ElementNode && attr(n, "id") == key {
					return p.id(n)
				}
			}
			return 0
		},
		"nodeType":  p.nodeType,
		"first":     func(id int) int { return p.id(p.node(id).FirstChild) },
		"last":      func(id int) int { return p.id(p.node(id).LastChild) },
		"previous":  func(id int) int { return p.id(p.node(id).PrevSibling) },
		"next":      func(id int) int { return p.id(p.node(id).NextSibling) },
		"parent":    func(id int) int { return p.id(p.node(id).Parent) },
		"tag":       func(id int) string { return p.node(id).Data },
		"namespace": func(id int) string { return p.node(id).Namespace },
		"editable":  func(id int) bool { return editable(p.node(id)) },
		"tabOrder":  p.tabOrder,
		"disabled":  func(id int) bool { return disabled(p.node(id)) },
		"selectedIndex": func(id int) int {
			return slices.IndexFunc(options(p.node(id)), func(o Option) bool { return o.Selected })
		},
		"currentScript": func() int { return p.id(p.currentScript) },
		"create": func(tag, namespace string) int {
			n := element(tag)
			if namespace != "" {
				n.Data, n.Namespace = tag, namespace
			}
			return p.id(n)
		},
		"createText":      func(value string) int { return p.id(&html.Node{Type: html.TextNode, Data: value}) },
		"createComment":   func(value string) int { return p.id(&html.Node{Type: html.CommentNode, Data: value}) },
		"createFragment":  func() int { return p.id(&html.Node{Type: html.DocumentNode}) },
		"templateContent": func(id int) int { return p.id(p.templateContent(p.node(id))) },
		"children":        p.childIDs,
		"insert":          p.insertNode,
		"remove":          p.removeNode,
		"attributeNames": func(id int) []string {
			var keys []string
			for _, a := range p.node(id).Attr {
				keys = append(keys, a.Key)
			}
			return keys
		},
		"get": func(id int, k string) any {
			n := p.node(id)
			if !has(n, k) {
				return nil
			}
			return attr(n, k)
		},
		"set": func(id int, k, v string) {
			n := p.node(id)
			set(n, k, v)
			if n.Data == "link" && (k == "href" || k == "rel") {
				delete(p.startedScripts, n)
				p.queueScript(n)
			} else if k == "src" {
				p.queueScript(n)
			}
		},
		"unset": func(id int, k string) { remove(p.node(id), k) },
		"text": func(id int) string {
			n := p.node(id)
			if n.Type == html.CommentNode {
				return n.Data
			}
			return textContent(n)
		},
		"setText": p.setNodeText,
		"clone": func(id int) int {
			n := p.node(id)
			return p.id(&html.Node{Type: n.Type, Data: n.Data, DataAtom: n.DataAtom, Namespace: n.Namespace, Attr: slices.Clone(n.Attr)})
		},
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
			context := n
			if n != nil && n.Type == html.DocumentNode && n != p.doc {
				context = element("div")
			}
			if context == nil || context.Type != html.ElementNode {
				panic(p.vm.NewTypeError("missing insertion context"))
			}
			nodes, err := html.ParseFragment(strings.NewReader(src), context)
			if err != nil {
				panic(p.vm.NewTypeError("cannot parse fragment"))
			}
			for _, child := range nodes {
				p.detachTemplates(child)
			}
			if position == "replace" {
				if isTemplate(n) {
					n = p.templateContent(n)
				}
				replaceChildren(n, nodes...)
			} else {
				for _, child := range nodes {
					n.InsertBefore(child, before)
				}
			}
		},
		"scrollContent": func(id int) int {
			size := 0
			visible(p.node(id), func(n *html.Node) {
				switch n.Type {
				case html.ElementNode:
					size++
				case html.TextNode:
					size += len(strings.TrimSpace(n.Data))
				}
			})
			return size
		},
		"scrolled":      func(x, y float64) { p.scrollX, p.scrollY = x, y },
		"historyLength": func() int { return len(p.history.entries) },
		"historyState":  func() string { return p.history.active().state },
		"currentURL":    func() string { return p.url.String() },
		"updateHistory": p.updateHistory,
		"traverse": func(delta int) {
			if _, err := p.history.target(delta); err == nil {
				p.next = traverse(delta)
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
		"fetch":          p.scriptRequest,
		"startFetch":     p.startFetch,
		"pullFetch":      p.pullFetch,
		"bufferFetch":    p.bufferFetch,
		"openSocket":     p.openSocket,
		"sendSocket":     p.sendSocket,
		"closeSocket":    p.closeSocket,
		"socketBuffered": p.socketBuffered,
		"openSource":     p.openSource,
		"closeSource":    p.closeSource,
		"fetchAsync":     p.startRequest,
		"cancelRequest":  p.cancelRequest,
		"setTimer":       p.setTimer,
		"clearTimer":     func(id int) { delete(p.clock.timers, id) },
		"timeOrigin":     float64(p.clock.started.UnixMilli()),
		"now":            func() float64 { return float64(p.clock.now()) / float64(time.Millisecond) },
		"packBytes":      func(buf sobek.ArrayBuffer) string { return base64.StdEncoding.EncodeToString(buf.Bytes()) },
		"unpackBytes": func(data string) sobek.ArrayBuffer {
			buf, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				panic(p.vm.NewTypeError("invalid buffer"))
			}
			return p.vm.NewArrayBuffer(buf)
		},
		"randomBytes": func(n int) sobek.ArrayBuffer {
			if n < 0 || n > 65536 {
				panic(p.vm.NewTypeError("invalid random byte count"))
			}
			b := make([]byte, n)
			rand.Read(b)
			return p.vm.NewArrayBuffer(b)
		},
		"encodeText": func(text string) sobek.ArrayBuffer { return p.vm.NewArrayBuffer([]byte(text)) },
		"decodeUTF8": p.decodeUTF8,
		"decodeText": func(data []byte) string { return string(data) },
		"clearFiles": func(id int) { delete(p.files, p.node(id)) },
		"formFields": func(form, button int) []formField {
			fields, _ := p.formFields(p.node(form), p.nodes[button], "")
			return fields
		},
	}
}
