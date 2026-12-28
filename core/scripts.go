package core

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/andybalholm/cascadia"
	"github.com/evanw/esbuild/pkg/api"
	"github.com/grafana/sobek"
	"golang.org/x/net/html"
)

type scriptPolicy struct {
	origins     map[string]bool
	client      *http.Client
	maxRequests int
	maxBytes    int64
}

var (
	errScriptRequests = errors.New("javascript.maxScriptRequests exceeded")
	errScriptBytes    = errors.New("javascript.maxScriptBytes exceeded")
)

type scriptBudget struct {
	requests  int
	remaining atomic.Int64 // Shared by static imports and concurrent import() workers.
}

func httpsHost(u *url.URL) string {
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func (s *scriptPolicy) allows(u *url.URL) bool {
	return s.origins[httpsHost(u)]
}

func approvedHosts(origins []string, field string) (map[string]bool, error) {
	hosts := make(map[string]bool)
	for _, raw := range origins {
		u, err := url.Parse(raw)
		if err != nil || httpsHost(u) == "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(raw, "?#*") {
			return nil, fmt.Errorf("javascript.%s requires bare HTTPS origins on port 443", field)
		}
		hosts[httpsHost(u)] = true
	}
	return hosts, nil
}

func (s *scriptPolicy) init(cfg JavaScriptConfig, transport *http.Transport) error {
	s.maxRequests, s.maxBytes = cfg.MaxScriptRequests, cfg.MaxScriptBytes
	if len(cfg.ScriptOrigins) == 0 {
		return nil
	}
	var err error
	s.origins, err = approvedHosts(cfg.ScriptOrigins, "scriptOrigins")
	if err != nil {
		return err
	}
	// CDN scripts never use a browsing profile, including on redirects.
	s.client = &http.Client{Transport: externalTransport(transport), CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 6 || !s.allows(req.URL) {
			return ErrOrigin
		}
		return nil
	}}
	return nil
}

// Only digests using the strongest supported algorithm can satisfy integrity.
func scriptIntegrity(code, integrity string) bool {
	fields := strings.Fields(integrity)
	if len(fields) == 0 {
		return true
	}
	for _, alg := range []string{"sha512", "sha384", "sha256"} {
		var digest []byte
		for _, token := range fields {
			encoded, ok := strings.CutPrefix(token, alg+"-")
			if !ok {
				continue
			}
			if digest == nil {
				switch alg {
				case "sha512":
					d := sha512.Sum512([]byte(code))
					digest = d[:]
				case "sha384":
					d := sha512.Sum384([]byte(code))
					digest = d[:]
				case "sha256":
					d := sha256.Sum256([]byte(code))
					digest = d[:]
				}
			}
			expected, err := base64.StdEncoding.DecodeString(encoded)
			if err == nil && bytes.Equal(expected, digest) {
				return true
			}
		}
		if digest != nil {
			return false
		}
	}
	return false
}

func (p *page) scriptBase() *url.URL {
	if el := cascadia.Query(p.doc, cascadia.MustCompile("base[href]")); el != nil {
		if u, err := p.url.Parse(attr(el, "href")); err == nil {
			return u
		}
	}
	return p.url
}

func (p *page) fetchScript(src *url.URL, module bool) (*response, error) {
	resp, err := p.turn.load(&request{target: src, method: "GET", script: &p.turn.scripts})
	return p.checkScript(src, module, resp, err)
}

func (p *page) checkScript(src *url.URL, module bool, resp *response, err error) (*response, error) {
	if err == errScriptRequests || err == errScriptBytes {
		p.warn(err.Error())
		return nil, err
	}
	kind := "external script"
	if module {
		kind = "module"
	}
	if errors.Is(err, ErrOrigin) {
		if host := httpsHost(src); host != "" && len(host) <= 253 && !sameOrigin(src, p.url) && !p.s.scripts.allows(src) {
			return nil, fmt.Errorf("%s origin blocked (https://%s)", kind, src.Host)
		}
		return nil, fmt.Errorf("%s origin blocked", kind)
	}
	if err != nil {
		return nil, fmt.Errorf("%s unavailable", kind)
	}
	if resp.status < 200 || resp.status >= 300 {
		return nil, fmt.Errorf("%s request returned HTTP %d", kind, resp.status)
	}
	if module || !sameOrigin(src, p.url) || strings.EqualFold(resp.headers.Get("X-Content-Type-Options"), "nosniff") {
		switch resp.mediaType {
		case "application/javascript", "text/javascript", "application/ecmascript", "text/ecmascript", "application/x-javascript":
		default:
			return nil, errors.New("invalid script content type")
		}
	}
	return resp, nil
}

func isModule(n *html.Node) bool {
	return strings.EqualFold(strings.TrimSpace(attr(n, "type")), "module")
}

const jsGap = `(?:[\s\p{Zs}\x{FEFF}]|(?s:/\*.*?\*/)|//[^\r\n]*)*`

var asyncGenerator = regexp.MustCompile(`\basync\b` + jsGap + `(?:function\b` + jsGap + `)?\*`)

// lowerScript translates async generators and super references in class field initializers.
func lowerScript(code string) string {
	fields := strings.Contains(code, "super") && strings.Contains(code, "class")
	if !fields && (!strings.Contains(code, "async") || !asyncGenerator.MatchString(code)) {
		return code
	}
	result := api.Transform(code, api.TransformOptions{
		Supported: map[string]bool{"async-generator": false, "class-field": !fields, "class-private-field": !fields},
	})
	if len(result.Errors) != 0 {
		return code
	}
	return string(result.Code)
}

func (p *page) inDocument(n *html.Node) bool {
	for n.Parent != nil {
		n = n.Parent
	}
	return n == p.doc
}

func (p *page) queueScript(n *html.Node) {
	if n.Type != html.ElementNode || (n.Data != "script" && n.Data != "link") || p.startedScripts[n] || !p.inDocument(n) || closest(n, "template") != nil {
		return
	}
	if n.Data == "link" {
		if stylesheet(n) {
			p.scriptQueue = append(p.scriptQueue, n)
		}
		return
	}
	if strings.EqualFold(strings.TrimSpace(attr(n, "type")), "importmap") {
		p.registerImportMap(n)
	} else if has(n, "src") || isModule(n) {
		p.scriptQueue = append(p.scriptQueue, n)
	}
}

func stylesheet(n *html.Node) bool {
	return strings.TrimSpace(attr(n, "href")) != "" && slices.Contains(strings.Fields(strings.ToLower(attr(n, "rel"))), "stylesheet")
}

// loadStyleSheet settles dynamically inserted links that gate page startup.
func (p *page) loadStyleSheet(n *html.Node) error {
	if !stylesheet(n) || !p.inDocument(n) {
		return nil
	}
	p.startedScripts[n] = true
	event := "error"
	if u, err := p.scriptBase().Parse(attr(n, "href")); err == nil {
		res, err := p.turn.load(&request{target: u, method: "GET", script: &p.turn.scripts})
		if err == nil && res.status >= 200 && res.status < 300 && res.mediaType == "text/css" && scriptIntegrity(res.body, attr(n, "integrity")) {
			event = "load"
		}
	}
	if event == "error" {
		p.warn("stylesheet blocked or unavailable")
	}
	if _, err := p.dispatch(sobek.Undefined(), p.vm.ToValue("script"), p.vm.ToValue(p.id(n)), p.vm.ToValue(event)); err != nil {
		p.warn(p.scriptError("stylesheet event handler failed", err).Error())
	}
	return p.turn.ctx.Err()
}

func (p *page) runScript(node *html.Node) error {
	if p.startedScripts[node] || !p.inDocument(node) || closest(node, "template") != nil {
		return nil
	}
	if node.Data == "link" {
		return p.loadStyleSheet(node)
	}
	switch strings.ToLower(strings.TrimSpace(attr(node, "type"))) {
	case "importmap":
		p.registerImportMap(node)
		return nil
	case "", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		if has(node, "nomodule") {
			return nil
		}
	case "module":
	default:
		return nil
	}
	p.startedScripts[node] = true
	err := p.executeScript(node)
	if ctxErr := p.turn.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	if err != nil {
		p.warn(err.Error())
	}
	if has(node, "src") || (isModule(node) && err != nil) {
		event := "load"
		if err != nil {
			event = "error"
		}
		if _, err := p.dispatch(sobek.Undefined(), p.vm.ToValue("script"), p.vm.ToValue(p.id(node)), p.vm.ToValue(event)); err != nil {
			p.warn(p.scriptError("script event handler failed", err).Error())
		}
	}
	return p.turn.ctx.Err()
}

func (p *page) executeScript(node *html.Node) error {
	src := p.scriptBase()
	external := has(node, "src")
	if external {
		raw := strings.TrimSpace(attr(node, "src"))
		u, err := src.Parse(raw)
		if err != nil || raw == "" {
			return errors.New("invalid script URL")
		}
		src = u
	}
	if isModule(node) {
		var record sobek.ModuleRecord
		var err error
		if external {
			record, err = p.loadModule(src, attr(node, "integrity"))
		} else {
			record, err = p.parseModule(src, textContent(node))
		}
		if err != nil {
			return err
		}
		if err := linkModule(record); err != nil {
			return err
		}
		result := record.Evaluate(p.vm)
		if result == nil {
			return errors.New("module evaluation failed")
		}
		if result.State() == sobek.PromiseStateRejected {
			delete(p.diagnostics.unhandled, result)
			return errors.New(p.describeJS("module evaluation failed", result.Result()))
		}
		return nil
	}
	code := textContent(node)
	if external {
		resp, err := p.fetchScript(src, false)
		if err != nil {
			return err
		}
		if !scriptIntegrity(resp.body, attr(node, "integrity")) {
			return errors.New("script integrity mismatch")
		}
		src, code = resp.url, resp.body
	}
	p.currentScript = node
	_, err := p.vm.RunScript(src.String(), lowerScript(code))
	p.currentScript = nil
	if err != nil {
		p.warn(p.scriptError("page script failed", err).Error())
	}
	return nil
}
