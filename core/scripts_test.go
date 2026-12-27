package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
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

func TestModuleGraph(t *testing.T) {
	files := http.FileServer(http.Dir("../test-data/browser/modules"))
	var stateRequests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/entry.js":
			http.Redirect(w, r, "/lib/main.js", http.StatusFound)
			return
		case "/lib/state.js":
			stateRequests.Add(1)
		}
		files.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	s, err := New(Config{Origin: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	p, err := s.Open(t.Context(), "/")
	if err != nil || p.Text != "classic|interactive|true|/lib/main.js|1|1 Import" || p.Title != "counter 1" || len(p.Warnings) > 0 {
		t.Fatalf("module graph: %+v %v", p, err)
	}
	p, err = s.Do(t.Context(), Action{Op: "click", Selector: "button"})
	if err != nil || p.Title != "counter 2" || stateRequests.Load() != 1 || len(p.Warnings) > 0 {
		t.Fatalf("dynamic import: %+v %v, requested state %d times", p, err, stateRequests.Load())
	}
}

func TestModuleOrigins(t *testing.T) {
	s, err := New(Config{Origin: "https://app.example", AllowExternal: true, JavaScript: JavaScriptConfig{ScriptOrigins: []string{"https://cdn.app.example"}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "private", Domain: "app.example"})
			http.ServeFile(w, r, "../test-data/browser/modules/policy.html")
		case "/plain":
			w.Header().Set("Content-Type", "text/plain")
			io.WriteString(w, "document.title = 'plain'")
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
	})
	s.scripts.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Host != "cdn.app.example" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected module request %v", r)
		}
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/lib.js":
			io.WriteString(w, `import {value} from './value.js'; document.title = value`)
		case "/value.js":
			io.WriteString(w, `export const value = 'loaded'`)
		default:
			t.Errorf("unexpected module path %s", r.URL)
		}
	})
	p, err := s.Open(t.Context(), "/")
	if err != nil || p.Title != "loaded" || p.Text != "blocked|blocked|blocked|blocked" || !slices.Contains(p.Warnings, "script integrity mismatch") {
		t.Fatalf("module isolation: %+v %v", p, err)
	}
}

func TestDynamicModuleDownload(t *testing.T) {
	release := make(chan struct{})
	var requests atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "../test-data/browser/modules/dynamic.html")
	})
	mux.HandleFunc("/release", func(w http.ResponseWriter, r *http.Request) { close(release) })
	mux.HandleFunc("/delayed.js", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		select {
		case <-release:
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "export const value = await Promise.resolve('ready')")
		case <-r.Context().Done():
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s, err := New(Config{Origin: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p, err := s.Open(ctx, "/")
	if err != nil || p.Text != "true|ready|ready" || requests.Load() != 1 || len(p.Warnings) != 0 {
		t.Fatalf("concurrent imports: %+v %v, downloads %d", p, err, requests.Load())
	}
}
