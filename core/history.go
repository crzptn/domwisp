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

// Back loads the previous GET page in this tab.
func (s *Session) Back(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "back"})
}

// Forward loads the next GET page after Back.
func (s *Session) Forward(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "forward"})
}

// Reload fetches the current page again without adding a history entry.
func (s *Session) Reload(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "reload"})
}

// Only retain final GET URLs. A nil slot marks a POST result so that replay
// never requires saving form data or guessing a different request method.
type history struct {
	urls    []*url.URL
	current int
}

const maxHistory = 100

func (h *history) target(op string) (int, error) {
	if len(h.urls) == 0 {
		return 0, ErrNoHistory
	}
	if op == "reload" {
		if h.urls[h.current] == nil {
			return 0, ErrPostReplay
		}
		return h.current, nil
	}
	step := 1
	if op == "back" {
		step = -1
	}
	for i := h.current + step; i >= 0 && i < len(h.urls); i += step {
		if h.urls[i] != nil {
			return i, nil
		}
	}
	return 0, ErrNoHistory
}

// A negative index starts a new branch. Traversals and reloads update the
// selected entry in place in case the server redirected to a new URL.
func (h *history) commit(index int, resp *response) {
	var u *url.URL
	if resp.method == http.MethodGet {
		u = resp.url
	}
	if index >= 0 {
		h.urls[index] = u
		h.current = index
		return
	}
	if h.current+1 < len(h.urls) {
		h.urls = slices.Delete(h.urls, h.current+1, len(h.urls))
	}
	if len(h.urls) == maxHistory {
		h.urls = slices.Delete(h.urls, 0, 1)
	}
	h.current = len(h.urls)
	h.urls = append(h.urls, u)
}
