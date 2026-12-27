package core

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
	"github.com/grafana/sobek"
)

const maxSockets = 8

type pageSocket struct {
	callback sobek.Callable
	cancel   context.CancelFunc
	queue    *socketQueue
}

type socketQueue struct {
	writes   chan socketWrite
	buffered atomic.Int64
}

type socketWrite struct {
	kind   websocket.MessageType
	data   []byte
	code   websocket.StatusCode
	reason string
}

type socketEvent struct {
	kind string
	text string
	data []byte
	code int
}

func (p *page) openSocket(raw string, protocols []string, fn sobek.Value) int {
	callback, ok := sobek.AssertFunction(fn)
	u, err := url.Parse(raw)
	if !ok || err != nil || u.Fragment != "" || len(p.sockets) >= maxSockets {
		return 0
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	default:
		return 0
	}
	client, req, err := p.turn.prepare(get(u))
	if err != nil {
		p.warn("WebSocket blocked")
		return 0
	}
	// The handshake shares the page's jar and transport. Redirects cannot
	// change the endpoint after the origin check.
	handshake := &http.Client{
		Jar: client.Jar, Transport: client.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req.Header.Set("Origin", p.url.Scheme+"://"+p.url.Host)
	options := websocket.DialOptions{HTTPClient: handshake, HTTPHeader: req.Header, Subprotocols: protocols}
	ctx, cancel := context.WithCancel(p.s.loop.ctx)
	p.requestID++
	id := p.requestID
	queue := &socketQueue{writes: make(chan socketWrite, 33)}
	p.sockets[id] = pageSocket{callback: callback, cancel: cancel, queue: queue}
	results := p.results
	p.s.loop.workers.Go(func() {
		emit := func(event socketEvent) bool {
			select {
			case results <- networkResult{id: id, socket: &event}:
				return true
			case <-ctx.Done():
				return false
			}
		}
		end := queue.run(ctx, raw, &options, emit)
		emit(end)
	})
	return id
}

func (p *page) sendSocket(id int, data []byte, binary bool) bool {
	s, ok := p.sockets[id]
	if !ok {
		return false
	}
	q := s.queue
	// Leave one slot for close so it follows already accepted messages.
	if len(q.writes) >= cap(q.writes)-1 || q.buffered.Load()+int64(len(data)) > maxBody {
		return false
	}
	kind := websocket.MessageText
	if binary {
		kind = websocket.MessageBinary
	}
	q.buffered.Add(int64(len(data)))
	q.writes <- socketWrite{kind: kind, data: bytes.Clone(data)}
	return true
}

func (p *page) closeSocket(id, code int, reason string) {
	s, ok := p.sockets[id]
	if !ok {
		return
	}
	if code == 0 {
		s.cancel()
		delete(p.sockets, id)
		return
	}
	s.queue.writes <- socketWrite{code: websocket.StatusCode(code), reason: reason}
}

func (p *page) socketBuffered(id int) int64 {
	if s, ok := p.sockets[id]; ok {
		return s.queue.buffered.Load()
	}
	return 0
}

func (q *socketQueue) run(ctx context.Context, raw string, opts *websocket.DialOptions, emit func(socketEvent) bool) socketEvent {
	failed := socketEvent{kind: "close", code: 1006}
	dial, stop := context.WithTimeout(ctx, 30*time.Second)
	conn, _, err := websocket.Dial(dial, raw, opts)
	stop()
	if err != nil {
		return failed
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxBody)
	if !emit(socketEvent{kind: "open", text: conn.Subprotocol()}) {
		return failed
	}

	writing, cancel := context.WithCancel(ctx)
	done := make(chan socketEvent, 1)
	go func() { done <- q.write(writing, conn) }()
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			cancel()
			local := <-done
			var closeErr websocket.CloseError
			if errors.As(err, &closeErr) {
				return socketEvent{kind: "close", code: int(closeErr.Code), text: closeErr.Reason}
			}
			if local.code != 0 {
				return local
			}
			return failed
		}
		event := socketEvent{kind: "binary", data: data}
		if kind == websocket.MessageText {
			if !utf8.Valid(data) {
				break
			}
			event = socketEvent{kind: "message", text: string(data)}
		}
		if !emit(event) {
			break
		}
	}
	cancel()
	<-done
	return failed
}

func (q *socketQueue) write(ctx context.Context, conn *websocket.Conn) socketEvent {
	for {
		select {
		case <-ctx.Done():
			return socketEvent{}
		case msg := <-q.writes:
			if msg.code != 0 {
				if err := conn.Close(msg.code, msg.reason); err == nil {
					return socketEvent{kind: "close", code: int(msg.code), text: msg.reason}
				}
				return socketEvent{}
			}
			deadline, stop := context.WithTimeout(ctx, 30*time.Second)
			err := conn.Write(deadline, msg.kind, msg.data)
			stop()
			q.buffered.Add(-int64(len(msg.data)))
			if err != nil {
				return socketEvent{}
			}
		}
	}
}

func (t *turn) socketEvent(id int, event *socketEvent) error {
	p := t.page
	s, ok := p.sockets[id]
	if !ok {
		return nil
	}
	if event.kind == "close" {
		p.closeSocket(id, 0, "")
	}
	return t.callback(func() error {
		var value any = event.text
		if event.kind == "binary" {
			value = p.vm.NewArrayBuffer(event.data)
		}
		_, err := s.callback(sobek.Undefined(), p.vm.ToValue(event.kind), p.vm.ToValue(value), p.vm.ToValue(event.code))
		return err
	})
}
