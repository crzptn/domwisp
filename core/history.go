package core

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
)

var (
	ErrNoHistory  = errors.New("no matching page in session history")
	ErrPostReplay = errors.New("cannot reload a POST response")
)

// Back restores the previous entry, fetching it only when the document changes.
func (s *Session) Back(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "back"})
}

// Forward restores the next entry after [Session.Back].
func (s *Session) Forward(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "forward"})
}

// Reload fetches the current page again without adding a history entry.
func (s *Session) Reload(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "reload"})
}

const maxHistory = 100

// Entries for one document share an identity without retaining its DOM or runtime.
type historyDocument struct {
	post bool
}

type historyEntry struct {
	doc   *historyDocument
	url   *url.URL
	state string
}

type history struct {
	entries []historyEntry
	current int
}

func (h *history) active() historyEntry { return h.entries[h.current] }

func (h *history) target(delta int) (int, error) {
	if len(h.entries) == 0 {
		return 0, ErrNoHistory
	}
	if delta == 0 {
		if h.active().doc.post {
			return 0, ErrPostReplay
		}
		return h.current, nil
	}
	step := 1
	if delta < 0 {
		step = -1
	}
	for i := h.current + step; i >= 0 && i < len(h.entries); i += step {
		doc := h.entries[i].doc
		if doc.post && doc != h.active().doc {
			continue
		}
		delta -= step
		if delta == 0 {
			return i, nil
		}
	}
	return 0, ErrNoHistory
}

func (h *history) put(index int, entry historyEntry) {
	if index >= 0 {
		h.entries[index] = entry
		h.current = index
		return
	}
	if h.current+1 < len(h.entries) {
		h.entries = slices.Delete(h.entries, h.current+1, len(h.entries))
	}
	if len(h.entries) == maxHistory {
		h.entries = slices.Delete(h.entries, 0, 1)
	}
	h.current = len(h.entries)
	h.entries = append(h.entries, entry)
}

// loaded stages the new document's history before its first script runs.
// If loading fails, the previous page keeps its entries and forward branch.
func (h history) loaded(index int, resp *response, traverse bool) history {
	h.entries = slices.Clone(h.entries)
	entry := historyEntry{doc: &historyDocument{post: resp.method == http.MethodPost}, url: resp.url}
	if traverse && h.entries[index].url.String() == resp.url.String() {
		entry = h.entries[index]
	}
	h.put(index, entry)
	return h
}

func (p *page) updateHistory(raw, state string, replace bool) bool {
	if len(raw) > 16384 || len(state) > 64<<10 {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || !sameOrigin(u, p.url) {
		return false
	}
	index := -1
	if replace {
		index = p.history.current
	}
	p.history.put(index, historyEntry{doc: p.history.active().doc, url: u, state: state})
	p.url = u
	return true
}

func traverse(delta int) *request {
	return &request{traverse: true, delta: delta}
}
