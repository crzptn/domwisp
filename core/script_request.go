package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/grafana/sobek"
)

type scriptBody struct {
	Text   string
	Data   []byte
	Fields []formField
}

func (p *page) buildRequest(raw, method string, headers map[string]string, body scriptBody, timeout int) *request {
	u, err := p.url.Parse(raw)
	if err != nil {
		return nil
	}
	r := &request{target: u, method: strings.ToUpper(method), headers: headers, contentType: headers["content-type"], body: body.Text}
	if timeout > 0 {
		r.timeout = time.Duration(min(timeout, 30000)) * time.Millisecond
	}
	if body.Fields != nil {
		r.multipart = true
		r.body, r.contentType, err = multipartBody(body.Fields, p.s.uploads.maxSize)
		if err != nil {
			p.warn("multipart body too large")
			return nil
		}
	} else if body.Data != nil {
		r.binary = true
		r.body = string(body.Data)
	}
	return r
}

func (p *page) scriptRequest(raw, method string, headers map[string]string, body scriptBody, timeout int, binary bool) any {
	r := p.buildRequest(raw, method, headers, body, timeout)
	if r == nil {
		return nil
	}
	resp, err := p.turn.load(r)
	return p.scriptResponse(resp, err, binary, len(r.body))
}

func (p *page) scriptResponse(resp *response, err error, binary bool, sent int) any {
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return map[string]any{"timeout": true}
		}
		p.warn("fetch blocked or failed")
		return nil
	}
	visible := make(map[string]string)
	for name, values := range resp.headers {
		key := strings.ToLower(name)
		if key != "set-cookie" && key != "set-cookie2" {
			visible[key] = strings.Join(values, ", ")
		}
	}
	var data any = resp.body
	if binary {
		data = p.vm.NewArrayBuffer([]byte(resp.body))
	}
	return map[string]any{
		"status": resp.status, "statusText": resp.statusText,
		"headers": visible, "body": data, "url": resp.url.String(),
		"size": len(resp.body), "sent": sent,
	}
}

type pendingRequest struct {
	cancel   context.CancelFunc
	callback func(*response, error) error
	budget   *requestBudget
}

type networkResult struct {
	socket   *socketEvent
	source   *sourceEvent
	id       int
	response *response
	err      error
}

func (p *page) startRequest(raw, method string, headers map[string]string, body scriptBody, timeout int, binary bool, fn sobek.Value) int {
	callback, ok := sobek.AssertFunction(fn)
	if !ok {
		return 0
	}
	r := p.buildRequest(raw, method, headers, body, timeout)
	if r == nil {
		return 0
	}
	sent := len(r.body)
	return p.startAsync(r, func(resp *response, err error) error {
		value := p.scriptResponse(resp, err, binary, sent)
		_, err = callback(sobek.Undefined(), p.vm.ToValue(value))
		return err
	})
}

func (p *page) startAsync(r *request, callback func(*response, error) error) int {
	if len(p.pending) >= maxRequests {
		p.warn("request limit exceeded")
		return 0
	}
	client, req, err := p.turn.prepare(r)
	if err != nil {
		p.warn("fetch blocked or failed")
		return 0
	}
	loop := &p.s.loop
	ctx, cancel := context.WithCancel(loop.ctx)
	p.requestID++
	id := p.requestID
	p.pending[id] = pendingRequest{
		cancel: cancel, callback: callback, budget: p.turn.requestBudget,
	}
	results := p.results
	ready := r.moduleReady
	limit := r.timeout
	if limit == 0 {
		limit = 30 * time.Second
	}
	loop.workers.Go(func() {
		deadline, stop := context.WithTimeout(ctx, limit)
		defer stop()
		result := networkResult{id: id}
		select {
		case loop.slots <- struct{}{}:
			result.response, result.err = executeRequest(deadline, client, req)
			<-loop.slots
		case <-deadline.Done():
			result.err = deadline.Err()
		}
		if ready != nil {
			ready <- result
		}
		select {
		case results <- result:
		case <-ctx.Done():
		}
	})
	return id
}

func (p *page) cancelRequest(id int) {
	if pending, ok := p.pending[id]; ok {
		pending.cancel()
		delete(p.pending, id)
	}
}

func (p *page) cancelRequests() {
	for id := range p.sources {
		p.closeSource(id)
	}
	for id := range p.sockets {
		p.closeSocket(id, 0, "")
	}
	for id := range p.pending {
		p.cancelRequest(id)
	}
}

func (t *turn) complete(result networkResult) error {
	if result.source != nil {
		return t.sourceEvent(result.id, result.source)
	}
	if result.socket != nil {
		return t.socketEvent(result.id, result.socket)
	}
	p := t.page
	req, ok := p.pending[result.id]
	if !ok {
		return nil
	}
	p.cancelRequest(result.id)
	// Chained requests spend the original budget even after the action returns.
	previous := t.requestBudget
	t.requestBudget = req.budget
	defer func() { t.requestBudget = previous }()
	return t.callback(func() error {
		return req.callback(result.response, result.err)
	})
}
