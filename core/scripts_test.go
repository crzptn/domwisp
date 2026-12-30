package core

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestModuleBudget(t *testing.T) {
	source, err := os.ReadFile("../test-data/modules/large.js")
	if err != nil {
		t.Fatal(err)
	}
	const size = 5 << 19
	const part = "export default 1"
	const total = size + 25*len(part)
	bundle := string(source) + strings.Repeat(" ", size-len(source))
	mux := http.NewServeMux()
	mux.HandleFunc("/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, "../test-data/browser/modules/budget.html")
	})
	mux.HandleFunc("/large.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		io.WriteString(w, bundle)
	})
	mux.HandleFunc("/part.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		io.WriteString(w, part)
	})
	mux.HandleFunc("/label", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "fetched") })
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	for _, tc := range []struct {
		bytes    int64
		requests int
		want     string
		warning  string
	}{
		{int64(total), 26, "Loaded 2.5 MiB|25|fetched", ""},
		{int64(total) - 1, 26, "limited", "javascript.maxScriptBytes exceeded"},
		{int64(total), 25, "limited", "javascript.maxScriptRequests exceeded"},
	} {
		cfg := JavaScriptConfig{MaxScriptBytes: tc.bytes, MaxScriptRequests: tc.requests}
		s, err := New(Config{Origin: server.URL, JavaScript: cfg})
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Open(t.Context(), "/")
		s.Close()
		if err != nil || p.Title != tc.want || strings.Join(p.Warnings, "|") != tc.warning {
			t.Fatalf("script budgets %+v: %+v %v", cfg, p, err)
		}
	}
}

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
		case "/theme.css":
			w.Header().Set("Content-Type", "text/css")
			io.WriteString(w, "body { color: navy }")
		case "/tampered.js":
			io.WriteString(w, `output.textContent = 'tampered'`)
		case "/redirect":
			http.Redirect(w, r, "https://other.example/lib.js", http.StatusFound)
		default:
			t.Errorf("unexpected CDN path %s", r.URL)
		}
	})
	page, err := s.Open(t.Context(), "/")
	if err != nil || page.Text != "/lib.js|more|loaded|blocked|blocked|blocked|styled|blocked" || page.Title != "fetch blocked" {
		t.Fatalf("CDN isolation: %+v %v", page, err)
	}
}

func TestModuleGraph(t *testing.T) {
	files := http.FileServer(http.Dir("../test-data/browser/modules"))
	var stateRequests atomic.Int32
	second := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/assets/entry.js":
			http.Redirect(w, r, "/lib/main.js", http.StatusFound)
			return
		case "/lib/state.js":
			stateRequests.Add(1)
		case "/lib/first.js":
			select {
			case <-second:
			case <-r.Context().Done():
				return
			case <-time.After(3 * time.Second):
				t.Error("sibling module downloads ran serially")
			}
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "document.title += '1'")
			return
		case "/lib/second.js":
			close(second)
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "document.title += '2'")
			return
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
	if err != nil || p.Text != "classic12|interactive|true|/lib/main.js|1|1 Import" || p.Title != "counter 1" || len(p.Warnings) > 0 {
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
	if err != nil || p.Title != "loaded" || p.Text != "blocked|blocked|blocked|blocked|blocked|blocked" ||
		!slices.Contains(p.Warnings, "script integrity mismatch") || !slices.Contains(p.Warnings, "module origin blocked (https://blocked.example)") {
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

func TestClassicScriptDownloadsAndReuse(t *testing.T) {
	second := make(chan struct{})
	var request atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" {
			http.ServeFile(w, r, "../test-data/browser/scripts.html")
			return
		}
		w.Header().Set("Content-Type", "text/javascript")
		switch r.URL.Path {
		case "/first.js":
			select {
			case <-second:
			case <-time.After(3 * time.Second):
				t.Error("classic script downloads were serialized")
			}
			io.WriteString(w, "let order = 'first'")
		case "/second.js":
			n := request.Add(1)
			if n == 1 {
				close(second)
			}
			if n < 3 {
				io.WriteString(w, "order += ' second'")
			} else {
				io.WriteString(w, "order += ' changed'")
			}
		case "/private.js":
			w.Header().Set("Cache-Control", "private, no-store")
			io.WriteString(w, "document.querySelector('p').textContent = order")
		}
	}))
	t.Cleanup(server.Close)
	s, err := New(Config{Origin: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	for i, want := range []string{"first second", "first second", "first changed"} {
		old := s.cache.entries
		var previous compiledScript
		if len(old) > 0 {
			previous = old[len(old)-1]
		}
		p, err := s.Open(t.Context(), "/")
		if err != nil || p.Text != want || len(p.Warnings) > 0 {
			t.Fatalf("load %d: %+v %v", i, p, err)
		}
		if len(s.cache.entries) != 2 || i == 1 && previous.program != s.cache.entries[1].program {
			t.Fatal("cache missed an unchanged script or retained no-store content")
		}
	}
}

func TestRemovedScriptDownloads(t *testing.T) {
	started := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			http.ServeFile(w, r, "../test-data/browser/discard-scripts.html")
		case "/first.js":
			for range 2 {
				select {
				case <-started:
				case <-r.Context().Done():
					return
				}
			}
			w.Header().Set("Content-Type", "text/javascript")
			io.WriteString(w, "document.title='ready'")
		default:
			started <- struct{}{}
			<-r.Context().Done()
			canceled <- struct{}{}
		}
	}))
	t.Cleanup(server.Close)
	s, err := New(Config{Origin: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	p, err := s.Open(ctx, "/")
	if err != nil || p.Title != "ready" || p.PendingRequests != 0 || len(p.Warnings) > 0 {
		t.Fatalf("removed script held up navigation: %+v %v", p, err)
	}
	for range 2 {
		select {
		case <-canceled:
		case <-ctx.Done():
			t.Fatal("removed script download still running")
		}
	}
}
