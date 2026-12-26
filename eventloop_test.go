package domwisp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestConcurrentFetchAndXHR(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "parallel.html"))
	var arrived atomic.Int32
	ready := make(chan struct{})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if arrived.Add(1) == 3 {
			close(ready)
		}
		select {
		case <-ready:
		case <-r.Context().Done():
			return
		}
		http.SetCookie(w, &http.Cookie{Name: r.URL.Path[1:], Value: "yes"})
		io.WriteString(w, r.URL.Path)
	})
	mux.HandleFunc("/summary", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, len(r.Cookies()))
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	s := start(t, Config{Origin: ts.URL})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p, err := s.Open(ctx, "/")
	if err != nil || p.Text != "/profile|/messages|/notifications|3" || p.PendingRequests != 0 {
		t.Fatalf("requests reaching barrier: %d, page: %+v, error: %v", arrived.Load(), p, err)
	}
}

func TestBackgroundXHRLifecycle(t *testing.T) {
	for _, op := range []string{"click", "open", "close", "waitFor"} {
		t.Run(op, func(t *testing.T) {
			started, stopped, finish := make(chan struct{}), make(chan struct{}), make(chan struct{})
			mux := http.NewServeMux()
			mux.HandleFunc("/{$}", fixture(t, "background.html"))
			mux.HandleFunc("/work", func(w http.ResponseWriter, r *http.Request) {
				close(started)
				select {
				case <-r.Context().Done():
					close(stopped)
				case <-finish:
					io.WriteString(w, "done")
				}
			})
			mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next") })
			ts := httptest.NewServer(mux)
			t.Cleanup(ts.Close)
			s := start(t, Config{Origin: ts.URL, JavaScript: JavaScriptConfig{Timers: "real"}})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			do(t, s, Action{Op: "open", URL: "/", Background: true})
			select {
			case <-started:
			case <-ctx.Done():
				t.Fatal("timer did not start XHR between commands")
			}
			if snap, err := s.Snapshot(ctx); err != nil || snap.PendingRequests != 1 {
				t.Fatalf("in-flight snapshot: %+v %v", snap, err)
			}
			switch op {
			case "waitFor":
				close(finish)
				if _, err := s.WaitFor(ctx, "#ready", time.Second); err != nil {
					t.Fatal(err)
				}
				return
			case "click":
				if p, err := s.ClickSelector(ctx, "button"); err != nil || p.Title != "aborted" {
					t.Fatalf("abort: %+v %v", p, err)
				}
			case "open":
				if p, err := s.Open(ctx, "/next"); err != nil || p.Text != "next" {
					t.Fatalf("navigate: %+v %v", p, err)
				}
			case "close":
				s.Close()
			}
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal("request survived", op)
			}
		})
	}
}

func TestVirtualClockOrder(t *testing.T) {
	s, _ := openFixture(t, "timing.html")
	p := do(t, s, Action{Op: "wait", MS: 5000})
	if p.Text != "10 queued microtask timeout frame16 20 queued microtask" {
		t.Fatalf("timer ordering: %+v", p)
	}
}

func TestHistoryGraphIsolation(t *testing.T) {
	s, p := openFixture(t, "clones.html")
	if p.Title != "DataCloneError" || p.Text != "restored restored" {
		t.Fatalf("initial copies: %+v", p)
	}
	do(t, s, Action{Op: "back"})
	if p = do(t, s, Action{Op: "forward"}); p.Text != "restored restored restored" {
		t.Fatalf("popstate: %+v", p)
	}
	if p = do(t, s, Action{Op: "reload"}); p.Text != "restored" {
		t.Fatalf("new runtime: %+v", p)
	}
}

func TestQueuedTimeoutAndFetchAbort(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "abort-fetch.html"))
	mux.HandleFunc("/hold", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(stopped)
	})
	mux.HandleFunc("/queued", func(w http.ResponseWriter, r *http.Request) {
		t.Error("queued XHR bypassed the concurrency limit")
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	s := start(t, Config{Origin: ts.URL, JavaScript: JavaScriptConfig{MaxConcurrentRequests: 1}})
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p, err := s.Do(ctx, Action{Op: "open", URL: "/", Background: true})
	if err != nil || p.PendingRequests != 1 {
		t.Fatalf("background fetch: %+v %v", p, err)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("fetch did not start")
	}
	p, err = s.ClickSelector(ctx, "button")
	if err != nil || p.Title != "timeout|AbortError" || p.PendingRequests != 0 {
		t.Fatalf("request cancellation: %+v %v", p, err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("abort did not cancel the HTTP request")
	}
}

func TestCancelForegroundFetch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	stopped := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "abort-fetch.html"))
	mux.HandleFunc("/hold", func(w http.ResponseWriter, r *http.Request) {
		cancel()
		<-r.Context().Done()
		close(stopped)
	})
	mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "recovered") })
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	s := start(t, Config{Origin: ts.URL})
	if _, err := s.Open(ctx, "/"); err != context.Canceled {
		t.Fatalf("cancelled open: %v", err)
	}
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("fetch outlived its cancelled action")
	}
	if p := do(t, s, Action{Op: "open", URL: "/next"}); p.Text != "recovered" || p.PendingRequests != 0 {
		t.Fatalf("session after cancellation: %+v", p)
	}
}
