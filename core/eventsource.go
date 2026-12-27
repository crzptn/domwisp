package core

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/grafana/sobek"
	"golang.org/x/net/http/httpguts"
)

const maxEventSources = 6

type pageSource struct {
	callback sobek.Callable
	cancel   context.CancelFunc
}

type sourceEvent struct {
	kind, name, data, lastID string
}

func (p *page) openSource(raw string, fn sobek.Value) int {
	callback, ok := sobek.AssertFunction(fn)
	u, err := url.Parse(raw)
	if !ok || err != nil || len(p.sources) >= maxEventSources {
		return 0
	}
	client, req, err := p.turn.prepare(get(u))
	if err != nil {
		p.warn("EventSource blocked")
		return 0
	}
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Cache-Control", "no-cache")
	ctx, cancel := context.WithCancel(p.s.loop.ctx)
	p.requestID++
	id := p.requestID
	p.sources[id] = pageSource{callback: callback, cancel: cancel}
	results := p.results
	p.s.loop.workers.Go(func() {
		stream := eventStream{retry: 3 * time.Second, emit: func(event sourceEvent) bool {
			select {
			case results <- networkResult{id: id, source: &event}:
				return true
			case <-ctx.Done():
				return false
			}
		}}
		stream.run(ctx, client, req)
	})
	return id
}

func (p *page) closeSource(id int) {
	if source, ok := p.sources[id]; ok {
		source.cancel()
		delete(p.sources, id)
	}
}

func (t *turn) sourceEvent(id int, event *sourceEvent) error {
	p := t.page
	source, ok := p.sources[id]
	if !ok {
		return nil
	}
	if event.kind == "error" {
		p.closeSource(id)
	}
	return t.callback(func() error {
		_, err := source.callback(sobek.Undefined(), p.vm.ToValue(event.kind), p.vm.ToValue(event.name),
			p.vm.ToValue(event.data), p.vm.ToValue(event.lastID))
		return err
	})
}

type eventStream struct {
	emit   func(sourceEvent) bool
	retry  time.Duration
	lastID string
}

func (s *eventStream) run(ctx context.Context, client *http.Client, req *http.Request) {
	for ctx.Err() == nil {
		if !s.connect(ctx, client, req) {
			s.emit(sourceEvent{kind: "error"})
			return
		}
		if !s.emit(sourceEvent{kind: "retry"}) {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(s.retry):
		}
	}
}

// connect returns whether the stream can reconnect after this attempt.
func (s *eventStream) connect(ctx context.Context, client *http.Client, req *http.Request) bool {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	attempt := req.Clone(ctx)
	if s.lastID != "" && httpguts.ValidHeaderFieldValue(s.lastID) {
		attempt.Header.Set("Last-Event-ID", s.lastID)
	}
	// Limit the handshake without putting a deadline on the live stream.
	timeout := time.AfterFunc(30*time.Second, cancel)
	resp, err := client.Do(attempt)
	timeout.Stop()
	if err != nil {
		return resp == nil && !errors.Is(err, ErrOrigin)
	}
	defer resp.Body.Close()
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || err != nil || media != "text/event-stream" {
		return false
	}
	return s.emit(sourceEvent{kind: "open"}) && s.read(resp.Body)
}

func (s *eventStream) read(r io.Reader) bool {
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, maxBody+len("data: \r\n"))
	var afterCR bool
	var scanned int
	lines.Split(func(b []byte, _ bool) (int, []byte, error) {
		// A bare CR ends a line immediately, even if the next chunk is delayed.
		start := 0
		if afterCR && len(b) > 0 {
			afterCR = false
			if b[0] == '\n' {
				start = 1
			}
		}
		i := bytes.IndexAny(b[start+scanned:], "\r\n")
		if i < 0 {
			scanned = len(b) - start
			return start, nil, nil
		}
		i += start + scanned
		scanned = 0
		afterCR = b[i] == '\r'
		return i + 1, b[start:i], nil
	})

	var data strings.Builder
	var name string
	id := s.lastID
	first := true
	for lines.Scan() {
		line := strings.ToValidUTF8(lines.Text(), "\uFFFD")
		if first {
			line = strings.TrimPrefix(line, "\uFEFF")
			first = false
		}
		if line == "" {
			s.lastID = id
			if data.Len() > 0 {
				if name == "" {
					name = "message"
				}
				event := sourceEvent{kind: "message", name: name, data: strings.TrimSuffix(data.String(), "\n"), lastID: id}
				if !s.emit(event) {
					return false
				}
			}
			data.Reset()
			name = ""
			continue
		}
		field, value, _ := strings.Cut(line, ":")
		value = strings.TrimPrefix(value, " ")
		switch field {
		case "event":
			name = value
		case "data":
			if data.Len()+len(value) > maxBody {
				return false
			}
			data.WriteString(value)
			data.WriteByte('\n')
		case "id":
			if !strings.ContainsRune(value, 0) {
				id = value
			}
		case "retry":
			if ms, err := strconv.ParseUint(value, 10, 32); err == nil {
				s.retry = time.Duration(max(100, ms)) * time.Millisecond
			}
		}
	}
	return !errors.Is(lines.Err(), bufio.ErrTooLong)
}
