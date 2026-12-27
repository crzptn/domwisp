package domwisp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestEventSourceResume(t *testing.T) {
	disconnected := make(chan struct{})
	resume := make(chan struct{})
	var attempts atomic.Int32
	mux := http.NewServeMux()
	page := fixture(t, "eventsource.html")
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "private", HttpOnly: true})
		page(w, r)
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept") != "text/event-stream" || r.Header.Get("Cookie") != "sid=private" {
			t.Errorf("stream headers: %v", r.Header)
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		switch attempts.Add(1) {
		case 1:
			io.WriteString(w, "\uFEFFid: 7\r\n: keepalive\r\nretry: 100\r\ndata: hello\r\ndata: 🌎\r\n\r\n")
			w.(http.Flusher).Flush()
			select {
			case <-resume:
				io.WriteString(w, "id: 8\ndata: unfinished\n")
			case <-r.Context().Done():
			}
		case 2:
			if id := r.Header.Get("Last-Event-ID"); id != "7" {
				t.Errorf("resumed from %q, want last complete ID 7", id)
			}
			io.WriteString(w, "event: finish\rid: 8\rdata: done\r\rdata: late\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			close(disconnected)
		default:
			t.Error("reconnected after close")
			w.WriteHeader(http.StatusNoContent)
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL})
	do(t, s, Action{Op: "open", URL: "/"})
	p, err := s.WaitFor(t.Context(), "#started", 2*time.Second)
	if err != nil || p.Text != "open|7|hello/🌎" || p.PendingRequests != 0 {
		t.Fatalf("before EOF: %+v %v", p, err)
	}
	close(resume)
	p, err = s.WaitFor(t.Context(), "#done", 2*time.Second)
	if err != nil || p.Text != "open|7|hello/🌎|retry|open|8|done|closed" {
		t.Fatalf("after reconnect: %+v %v", p, err)
	}
	select {
	case <-disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("close did not cancel the active response")
	}
}

func TestEventSourcePolicyAndNavigation(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("cross-origin stream reached server")
	}))
	t.Cleanup(other.Close)
	disconnected := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "eventsource-policy.html", "{{other}}", other.URL))
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 302) })
	mux.HandleFunc("/wrong-type", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "data: invalid\n\n") })
	mux.HandleFunc("/stop", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("/oversized", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		line := "data: " + strings.Repeat("x", 1<<20) + "\n"
		io.WriteString(w, line+line+"\n")
	})
	mux.HandleFunc("/live", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		io.WriteString(w, "data: ready\n\n")
		w.(http.Flusher).Flush()
		<-r.Context().Done()
		close(disconnected)
	})
	mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next") })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL, AllowExternal: true})
	do(t, s, Action{Op: "open", URL: "/"})
	if p, err := s.WaitFor(t.Context(), "#blocked #ready", 2*time.Second); err != nil {
		t.Fatalf("stream policy: %+v %v", p, err)
	}
	do(t, s, Action{Op: "open", URL: "/next"})
	select {
	case <-disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("stream survived navigation")
	}
}
