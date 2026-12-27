package core

import (
	"io"
	"net/http"
	"testing"
)

func TestScriptOrigins(t *testing.T) {
	s, err := New(Config{Origin: "https://app.example", JavaScript: JavaScriptConfig{ScriptOrigins: []string{"https://cdn.app.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "app.example" {
			t.Errorf("unexpected request %s", r.URL)
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "private", Domain: "app.example"})
		http.ServeFile(w, r, "../test-data/browser/cdn.html")
	})
	s.scripts.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "cdn.app.example" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected CDN request %v", r)
		}
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/lib.js":
			io.WriteString(w, `window.library = new URL(document.currentScript.src).pathname`)
		case "/more.js":
			io.WriteString(w, `output.textContent += '|more'`)
		case "/tampered.js":
			io.WriteString(w, `output.textContent = 'tampered'`)
		case "/redirect":
			http.Redirect(w, r, "https://other.example/lib.js", http.StatusFound)
		default:
			t.Errorf("unexpected CDN path %s", r.URL)
		}
	})
	page, err := s.Open(t.Context(), "/")
	if err != nil || page.Text != "/lib.js|more|loaded|blocked|blocked|blocked" || page.Title != "fetch blocked" {
		t.Fatalf("CDN isolation: %+v %v", page, err)
	}
}
