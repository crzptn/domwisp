package core

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/grafana/sobek"
)

type scriptBody struct {
	Text        string
	Data        []byte
	Fields      []formField
	Credentials bool
}

func (p *page) buildRequest(raw, method string, headers map[string]string, body scriptBody, timeout int) *request {
	u, err := p.url.Parse(raw)
	if err != nil {
		return nil
	}
	r := &request{
		target: u, method: strings.ToUpper(method), headers: headers, contentType: headers["content-type"],
		body: body.Text, api: true, credentials: body.Credentials,
	}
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
	cancel    context.CancelFunc
	callback  func(*response, error) error
	fetch     *fetchStream
	budget    *requestBudget
	script    bool
	moduleURL string
}

type networkResult struct {
	socket   *socketEvent
	source   *sourceEvent
	id       int
	response *response
	chunk    []byte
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
	return p.startAsync(r, pendingRequest{callback: func(resp *response, err error) error {
		value := p.scriptResponse(resp, err, binary, sent)
		_, err = callback(sobek.Undefined(), p.vm.ToValue(value))
		return err
	}})
}

func (p *page) startAsync(r *request, pending pendingRequest) int {
	id, err := p.queueRequest(r, pending)
	if err != nil {
		p.warn("fetch blocked or failed")
	}
	return id
}

func (p *page) queueRequest(r *request, pending pendingRequest) (int, error) {
	pending.script = r.script != nil
	limit := maxRequests
	if pending.script {
		limit = p.s.scripts.maxRequests
	}
	if len(p.pending) >= limit {
		count := 0
		for _, other := range p.pending {
			if other.script == pending.script {
				count++
			}
		}
		if count >= limit {
			if pending.script {
				return 0, errScriptRequests
			}
			return 0, errors.New("request limit exceeded")
		}
	}
	client, req, err := p.turn.prepare(r)
	if err != nil {
		return 0, err
	}
	loop := &p.s.loop
	ctx, cancel := context.WithCancel(loop.ctx)
	p.requestID++
	id := p.requestID
	pending.cancel, pending.budget = cancel, p.turn.requestBudget
	p.pending[id] = pending
	results := p.results
	ready := r.scriptReady
	var pull <-chan struct{}
	if pending.fetch != nil {
		pull = pending.fetch.pull
	}
	timeout := r.timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	loop.workers.Go(func() {
		deadline := ctx
		if ready == nil {
			var stop context.CancelFunc
			deadline, stop = context.WithTimeout(ctx, timeout)
			defer stop()
		}
		result := networkResult{id: id}
		select {
		case loop.slots <- struct{}{}:
			// Queued imports get their download timeout once a slot opens.
			if ready != nil {
				var stop context.CancelFunc
				deadline, stop = context.WithTimeout(ctx, timeout)
				defer stop()
			}
			if pull != nil {
				result.err = streamFetch(deadline, client, req, id, pull, results)
			} else {
				result.response, result.err = executeRequest(deadline, client, req, r.script)
			}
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
	return id, nil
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
	if req.fetch == nil || (result.response == nil && result.chunk == nil) {
		p.cancelRequest(result.id)
	}
	// Chained requests spend the original budget even after the action returns.
	previous := t.requestBudget
	t.requestBudget = req.budget
	defer func() { t.requestBudget = previous }()
	return t.callback(func() error {
		if req.fetch != nil {
			return p.deliverFetch(req.fetch, result)
		}
		return req.callback(result.response, result.err)
	})
}
