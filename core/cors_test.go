package core

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

func TestRequestOrigins(t *testing.T) {
	const origin = "https://app.example"
	cfg := Config{Origin: origin, JavaScript: JavaScriptConfig{RequestOrigins: []string{"https://api.app.example"}}}
	for _, post := range []bool{false, true} {
		cfg.AllowPost = post
		s, err := New(cfg)
		if err != nil {
			t.Fatal(err)
		}
		s.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "private", Domain: "app.example"})
			http.ServeFile(w, r, "../test-data/browser/cors.html")
		})
		var writes, checks atomic.Int32
		s.requests = testTransport(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Host != "api.app.example" || r.Header.Get("Origin") != origin || r.Header.Get("Cookie") != "" {
				t.Errorf("unexpected cross-origin request to %s with headers %v", r.URL, r.Header)
			}
			w.Header().Set("Access-Control-Allow-Origin", origin)
			switch r.Method + " " + r.URL.Path {
			case "OPTIONS /save", "OPTIONS /denied":
				checks.Add(1)
				if r.Header.Get("Access-Control-Request-Method") != "POST" ||
					r.Header.Get("Access-Control-Request-Headers") != "content-type,x-action" || r.Body != nil {
					t.Errorf("unexpected preflight: %v", r)
				}
				if r.URL.Path == "/save" {
					w.Header().Set("Access-Control-Allow-Headers", "X-Action, Content-Type")
				}
			case "POST /save":
				writes.Add(1)
				w.Header().Set("Access-Control-Expose-Headers", "X-Id")
				w.Header().Set("X-Id", "42")
				w.Header().Set("X-Private", "hidden")
				io.WriteString(w, "ok")
			case "GET /read":
				io.WriteString(w, "read")
			case "GET /wrong":
				w.Header().Set("Access-Control-Allow-Origin", "https://other.example")
			case "GET /redirect":
				http.Redirect(w, r, origin, http.StatusFound)
			case "GET /credentials":
				w.Header().Set("Access-Control-Allow-Origin", "*")
			default:
				t.Errorf("unexpected %s %s", r.Method, r.URL)
			}
		})
		page, err := s.Open(t.Context(), "/")
		s.Close()
		save := "blocked"
		var count int32
		if post {
			save, count = "cors/ok/42/false", 1
		}
		if err != nil || writes.Load() != count || checks.Load() != count*2 || page.Text != "read|"+save+"|blocked|blocked|blocked|blocked|blocked" {
			t.Fatalf("allowPost=%v: %d checks, %d writes, %+v %v", post, checks.Load(), writes.Load(), page, err)
		}
	}
}
