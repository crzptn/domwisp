package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/grafana/sobek"
)

type fetchStream struct {
	callback sobek.Callable
	pull     chan struct{}
	live     bool
}

func (p *page) startFetch(raw, method string, headers map[string]string, body scriptBody, fn sobek.Value) int {
	callback, ok := sobek.AssertFunction(fn)
	r := p.buildRequest(raw, method, headers, body, 0)
	if !ok || r == nil {
		return 0
	}
	stream := &fetchStream{callback: callback, pull: make(chan struct{}, 1)}
	return p.startAsync(r, pendingRequest{fetch: stream})
}

// pendingCount excludes live bodies unless the page asks for the entire response.
func (p *page) pendingCount() int {
	n := 0
	for _, req := range p.pending {
		if req.fetch == nil || !req.fetch.live {
			n++
		}
	}
	return n
}

func (p *page) bufferFetch(id int) {
	if stream := p.pending[id].fetch; stream != nil {
		stream.live = false
	}
}

func (p *page) pullFetch(id int) {
	if stream := p.pending[id].fetch; stream != nil {
		select {
		case stream.pull <- struct{}{}:
		default:
		}
	}
}

func (p *page) deliverFetch(stream *fetchStream, result networkResult) error {
	kind := "end"
	var value any
	switch {
	case result.err != nil:
		kind = "error"
		p.warn("fetch blocked or failed")
	case result.response != nil:
		stream.live = true
		kind, value = "headers", p.scriptResponse(result.response, nil, false, 0)
	case result.chunk != nil:
		kind, value = "data", p.vm.NewArrayBuffer(result.chunk)
	}
	_, err := stream.callback(sobek.Undefined(), p.vm.ToValue(kind), p.vm.ToValue(value))
	return err
}

// streamFetch reads at most one chunk per pull. Only the session loop enters Sobek.
func streamFetch(ctx context.Context, client *http.Client, req *http.Request, id int, pull <-chan struct{}, results chan<- networkResult) error {
	resp, body, err := openResponse(ctx, client, req)
	if err != nil {
		return err
	}
	if resp.redirect != nil {
		return ErrOrigin
	}
	defer body.Close()
	select {
	case results <- networkResult{id: id, response: resp}:
	case <-ctx.Done():
		return ctx.Err()
	}
	switch resp.status {
	case 204, 205, 304:
		return nil
	}
	buf := make([]byte, 32<<10)
	remaining := maxBody
	for {
		select {
		case <-pull:
		case <-ctx.Done():
			return ctx.Err()
		}
		n, err := body.Read(buf[:min(len(buf), remaining+1)])
		if n > remaining {
			return errors.New("response exceeds 2 MiB")
		}
		if n > 0 {
			remaining -= n
			select {
			case results <- networkResult{id: id, chunk: bytes.Clone(buf[:n])}:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}
