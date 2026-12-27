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
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/grafana/sobek"
	"golang.org/x/net/html"
)

type scriptPolicy struct {
	origins map[string]bool
	client  *http.Client
}

func scriptHost(u *url.URL) string {
	if u.Scheme != "https" || u.Opaque != "" || u.User != nil || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") || strings.HasSuffix(u.Host, ":") {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func (s *scriptPolicy) allows(u *url.URL) bool {
	return s.origins[scriptHost(u)]
}

func (s *scriptPolicy) init(origins []string, transport *http.Transport) error {
	if len(origins) == 0 {
		return nil
	}
	s.origins = make(map[string]bool)
	for _, raw := range origins {
		u, err := url.Parse(raw)
		if err != nil || scriptHost(u) == "" || (u.Path != "" && u.Path != "/") || strings.ContainsAny(raw, "?#*") {
			return errors.New("javascript.scriptOrigins requires bare HTTPS origins on port 443")
		}
		s.origins[scriptHost(u)] = true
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
	resp, err := p.turn.load(&request{target: src, method: "GET", script: true})
	return p.checkScript(src, module, resp, err)
}

func (p *page) checkScript(src *url.URL, module bool, resp *response, err error) (*response, error) {
	if module && err != nil {
		if p.turn.requests > maxRequests {
			return nil, errors.New("module request limit exceeded")
		}
		if errors.Is(err, ErrOrigin) {
			return nil, errors.New("module origin blocked")
		}
	}
	if module && resp != nil && (resp.status < 200 || resp.status >= 300) {
		return nil, fmt.Errorf("module request returned HTTP %d", resp.status)
	}
	if err != nil || resp.status < 200 || resp.status >= 300 {
		return nil, errors.New("external script blocked or unavailable")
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

func (p *page) queueScript(n *html.Node) {
	if n.Data == "script" && (has(n, "src") || isModule(n)) && !p.startedScripts[n] && closest(n, "html") != nil {
		p.scriptQueue = append(p.scriptQueue, n)
	}
}

func (p *page) runScript(node *html.Node) error {
	if p.startedScripts[node] || closest(node, "template") != nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(attr(node, "type"))) {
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
			p.warn("script event handler failed")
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
		if result := record.Evaluate(p.vm); result == nil || result.State() == sobek.PromiseStateRejected {
			return errors.New("module evaluation failed")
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
	_, err := p.vm.RunScript(src.String(), code)
	p.currentScript = nil
	if err != nil {
		p.warn("page script failed")
	}
	return nil
}
