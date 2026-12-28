package domwisp

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestFetchStream(t *testing.T) {
	resume := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "fetch-stream.html"))
	mux.HandleFunc("/parts.js", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "test-data/browser/parts.js")
	})
	mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Reply", "hello")
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "secret", HttpOnly: true})
		io.WriteString(w, "\uFEFFHi \xf0\x9f")
		w.(http.Flusher).Flush()
		select {
		case <-resume:
			io.WriteString(w, "\x8c\x8d!")
		case <-r.Context().Done():
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL})
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	if p, err := s.Open(ctx, "/"); err != nil || p.Title != "hello|false|false" || p.PendingRequests != 0 {
		t.Fatalf("headers: %+v %v", p, err)
	}
	p, err := s.WaitFor(ctx, "#partial", 2*time.Second)
	if err != nil || p.Text != "Hi" {
		t.Fatalf("before EOF: %+v %v", p, err)
	}
	close(resume)
	p, err = s.WaitFor(ctx, "#finished", 2*time.Second)
	if err != nil || p.Text != "Hi 🌍!" || p.Title != "hello|false|false|true|TypeError" || len(p.Warnings) != 0 {
		t.Fatalf("after EOF: %+v %v", p, err)
	}
}

func TestCancelFetchBody(t *testing.T) {
	for _, op := range []string{"abort", "reader", "navigate"} {
		t.Run(op, func(t *testing.T) {
			stopped := make(chan struct{})
			mux := http.NewServeMux()
			mux.HandleFunc("/{$}", fixture(t, "cancel-stream.html"))
			mux.HandleFunc("/stream", func(w http.ResponseWriter, r *http.Request) {
				w.(http.Flusher).Flush()
				<-r.Context().Done()
				close(stopped)
			})
			mux.HandleFunc("/next", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "next") })
			server := httptest.NewServer(mux)
			t.Cleanup(server.Close)
			s := start(t, Config{Origin: server.URL})
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if _, err := s.Open(ctx, "/?"+op); err != nil {
				t.Fatal(err)
			}
			if op == "navigate" {
				if _, err := s.Open(ctx, "/next"); err != nil {
					t.Fatal(err)
				}
			} else {
				want := "AbortError"
				if op == "reader" {
					want = "closed"
				}
				if p, err := s.ClickSelector(ctx, "#ready"); err != nil || p.Title != want || len(p.Warnings) != 0 {
					t.Fatalf("pending read: %+v %v", p, err)
				}
			}
			select {
			case <-stopped:
			case <-ctx.Done():
				t.Fatal("response body survived cancellation")
			}
		})
	}
}

func TestFetchBodyLimits(t *testing.T) {
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("cross-origin redirect followed")
	}))
	t.Cleanup(other.Close)
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", fixture(t, "fetch-body.html"))
	mux.HandleFunc("/outside", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, 302) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Write(bytes.Repeat([]byte{0xff}, 2<<20))
		if r.URL.Path == "/large" {
			w.Write([]byte{0})
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL, AllowExternal: true})
	if p := do(t, s, Action{Op: "open", URL: "/"}); p.Text != "2097152/255/true|TypeError|TypeError" {
		t.Fatalf("body consumption: %+v", p)
	}
}

func TestTextStreamBoundaries(t *testing.T) {
	_, p := openFixture(t, "encoding.html")
	if p.Title != "TypeError" || p.Text != "1/1 A🌍B" || len(p.Warnings) > 0 {
		t.Fatalf("UTF-16 and UTF-8 chunk boundaries: %+v", p)
	}
}
