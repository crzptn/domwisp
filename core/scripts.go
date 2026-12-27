package core

import (
	"bytes"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/andybalholm/cascadia"
	"github.com/dop251/goja"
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

func (p *page) scriptSource(node *html.Node) (string, bool) {
	base := p.url
	if el := cascadia.Query(p.doc, cascadia.MustCompile("base[href]")); el != nil {
		if u, err := base.Parse(attr(el, "href")); err == nil {
			base = u
		}
	}
	raw := strings.TrimSpace(attr(node, "src"))
	src, err := base.Parse(raw)
	if err != nil || raw == "" {
		p.warn("invalid script URL")
		return "", false
	}
	resp, err := p.turn.load(&request{target: src, method: "GET", script: true})
	if err != nil || resp.status < 200 || resp.status >= 300 {
		p.warn("external script blocked or unavailable")
		return "", false
	}
	if !sameOrigin(src, p.url) || strings.EqualFold(resp.headers.Get("X-Content-Type-Options"), "nosniff") {
		switch resp.mediaType {
		case "application/javascript", "text/javascript", "application/ecmascript", "text/ecmascript", "application/x-javascript":
		default:
			p.warn("invalid script content type")
			return "", false
		}
	}
	if !scriptIntegrity(resp.body, attr(node, "integrity")) {
		p.warn("script integrity mismatch")
		return "", false
	}
	return resp.body, true
}

func (p *page) queueScript(n *html.Node) {
	if n.Data == "script" && has(n, "src") && !p.startedScripts[n] && closest(n, "html") != nil {
		p.scriptQueue = append(p.scriptQueue, n)
	}
}

func (p *page) runScript(node *html.Node) error {
	if p.startedScripts[node] || closest(node, "template") != nil {
		return nil
	}
	switch strings.ToLower(strings.TrimSpace(attr(node, "type"))) {
	case "", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
	case "module":
		p.warn("module scripts unsupported")
		return nil
	default:
		return nil
	}
	p.startedScripts[node] = true
	code, loaded := textContent(node), true
	external := has(node, "src")
	if external {
		code, loaded = p.scriptSource(node)
	}
	if err := p.turn.ctx.Err(); err != nil {
		return err
	}
	if loaded {
		p.currentScript = node
		_, err := p.vm.RunScript("page.js", code)
		p.currentScript = nil
		if err != nil {
			p.warn("page script failed")
		}
	}
	if err := p.turn.ctx.Err(); err != nil {
		return err
	}
	if external {
		event := "load"
		if !loaded {
			event = "error"
		}
		if _, err := p.dispatch(goja.Undefined(), p.vm.ToValue("script"), p.vm.ToValue(p.id(node)), p.vm.ToValue(event)); err != nil {
			p.warn("script event handler failed")
		}
	}
	return p.turn.ctx.Err()
}
