package core

import (
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

type scriptDownload struct {
	src   string
	id    int
	ready chan networkResult
	err   error
}

// releaseScriptDownloads drops speculative loads for scripts removed or
// changed by an earlier script. A pending import() still needs its callback.
func (p *page) releaseScriptDownloads() {
	p.downloads = nil
	for id, req := range p.pending {
		if !req.script {
			continue
		}
		if file := p.modules[req.moduleURL]; file != nil {
			if len(file.waiters) != 0 {
				continue
			}
			if file.ready != nil {
				delete(p.modules, req.moduleURL)
			}
		}
		p.cancelRequest(id)
	}
}

// prefetchScripts overlaps downloads while runScript keeps control of
// execution order, integrity checks and load events on the page loop.
func (p *page) prefetchScripts(nodes []*html.Node) {
	base := p.scriptBase()
	for _, node := range nodes {
		raw := strings.TrimSpace(attr(node, "src"))
		if node.Data != "script" || raw == "" || p.startedScripts[node] || !p.inDocument(node) || closest(node, "template") != nil {
			continue
		}
		src, err := base.Parse(raw)
		if err != nil {
			continue
		}
		if isModule(node) {
			if p.modules[src.String()] == nil {
				p.startModule(src)
			}
			continue
		}
		if !classicScript(node) {
			continue
		}
		if p.downloads == nil {
			p.downloads = make(map[*html.Node]scriptDownload)
		}
		if _, ok := p.downloads[node]; ok {
			continue
		}
		d := scriptDownload{src: src.String(), ready: make(chan networkResult, 1)}
		r := &request{target: src, method: "GET", script: &p.turn.scripts, scriptReady: d.ready}
		d.id, d.err = p.queueRequest(r, pendingRequest{callback: func(*response, error) error { return nil }})
		p.downloads[node] = d
	}
}

func (p *page) classicSource(node *html.Node, src *url.URL) (*response, error) {
	d, ok := p.downloads[node]
	if !ok {
		return p.fetchScript(src, false)
	}
	delete(p.downloads, node)
	defer p.cancelRequest(d.id)
	if d.src != src.String() {
		return p.fetchScript(src, false)
	}
	if d.err != nil {
		return p.checkScript(src, false, nil, d.err)
	}
	select {
	case result := <-d.ready:
		return p.checkScript(src, false, result.response, result.err)
	case <-p.turn.ctx.Done():
		return nil, p.turn.ctx.Err()
	}
}

func classicScript(node *html.Node) bool {
	switch strings.ToLower(strings.TrimSpace(attr(node, "type"))) {
	case "", "text/javascript", "application/javascript", "text/ecmascript", "application/ecmascript":
		return !has(node, "nomodule")
	}
	return false
}
