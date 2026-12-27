package domwisp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestWebSocketSession(t *testing.T) {
	mux := http.NewServeMux()
	page := fixture(t, "websocket.html")
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "private", HttpOnly: true})
		page(w, r)
	})
	mux.HandleFunc("/socket", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Cookie") != "sid=private" || r.UserAgent() != "agent-test" {
			t.Errorf("handshake: %v", r.Header)
		}
		http.SetCookie(w, &http.Cookie{Name: "connected", Value: "yes"})
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"feed"}})
		if err != nil {
			t.Error(err)
			return
		}
		defer c.CloseNow()
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		for range 2 {
			kind, data, err := c.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if err := c.Write(ctx, kind, data); err != nil {
				t.Error(err)
				return
			}
		}
		if _, _, err := c.Read(ctx); websocket.CloseStatus(err) != 4001 {
			t.Errorf("client close: %v", err)
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL, Browser: BrowserConfig{UserAgent: "agent-test"}})
	do(t, s, Action{Op: "open", URL: "/"})
	p, err := s.WaitFor(t.Context(), "#closed", 3*time.Second)
	if err != nil || p.Text != "feed|hello 🌎|255,0|4001|done|true|connected=yes" {
		t.Fatalf("socket messages and close: %+v %v", p, err)
	}
}

func TestWebSocketPolicyAndNavigation(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("cross-origin socket reached server") }))
	t.Cleanup(other.Close)
	stopped := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "socket-policy.html", "{{other}}", other.URL))
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/private", 302) })
	mux.HandleFunc("/private", func(w http.ResponseWriter, r *http.Request) { t.Error("WebSocket followed redirect") })
	mux.HandleFunc("/live", func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.CloseNow()
		_, _, _ = c.Read(t.Context())
		close(stopped)
	})
	mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next") })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL, AllowExternal: true})
	do(t, s, Action{Op: "open", URL: "/"})
	p, err := s.WaitFor(t.Context(), "#blocked #ready", 3*time.Second)
	if err != nil || p.Title != "blocked|blocked" {
		t.Fatalf("socket policy: %+v %v", p, err)
	}
	do(t, s, Action{Op: "open", URL: "/next"})
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("socket survived navigation")
	}
}
