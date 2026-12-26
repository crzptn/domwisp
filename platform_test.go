package domwisp

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMultipartRequests(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /", fixture(t, "multipart.html"))
	mux.HandleFunc("POST /", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Errorf("multipart: %v", err)
			w.WriteHeader(400)
			return
		}
		if !slices.Equal(r.PostForm["tag"], []string{"a", "b", "c"}) {
			t.Errorf("%s sent tags %v", r.URL, r.PostForm["tag"])
		}
		if r.URL.Path == "/xhr" {
			if r.Header.Get("X-Requested-With") != "XMLHttpRequest" || r.Header.Get("Cookie") != "" ||
				r.PostForm.Has("action") || !slices.Equal(r.PostForm["note"], []string{"replaced"}) {
				t.Errorf("unexpected XHR: %v %v", r.Header, r.PostForm)
			}
			f, file, err := r.FormFile("upload")
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			if b, err := io.ReadAll(f); err != nil || file.Filename != "bytes.bin" || string(b) != "\x00\xffA" {
				t.Errorf("binary upload: %q %x %v", file.Filename, b, err)
			}
			w.Header().Set("Set-Cookie", "test=value; HttpOnly")
			w.Header().Set("X-Check", "yes")
			w.WriteHeader(201)
			io.WriteString(w, `{"message":"saved"}`)
			return
		}
		if r.PostForm.Get("action") != "publish" {
			t.Errorf("%s lost submitter: %v", r.URL, r.PostForm)
		}
		io.WriteString(w, r.URL.Path)
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowPost: true})
	do(t, s, Action{Op: "open", URL: "/"})
	p := do(t, s, Action{Op: "click", Selector: "#send"})
	if !strings.Contains(p.Text, "1|sent|2|3|4|201|saved|yes") || strings.Contains(p.Text, "leak") || len(p.Warnings) != 0 {
		t.Fatalf("XHR lifecycle: %+v", p)
	}
	if p := do(t, s, Action{Op: "click", Selector: "#fetch"}); !strings.Contains(p.Text, "/fetch") {
		t.Fatalf("fetch: %+v", p)
	}
	if p := do(t, s, Action{Op: "click", Selector: "form button"}); p.Text != "/native" {
		t.Fatalf("multipart form: %+v", p)
	}
}

func TestXHRPolicyAndAbort(t *testing.T) {
	unexpected := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL)
	})
	other := httptest.NewServer(unexpected)
	defer other.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", fixture(t, "xhr-policy.html", "{{other}}", other.URL))
	mux.Handle("/", unexpected)
	ts := httptest.NewServer(mux)
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowExternal: true})
	p := do(t, s, Action{Op: "open", URL: "/"})
	if p.Text != "aborted|GET 0|POST 0" {
		t.Fatalf("XHR outcomes: %+v", p)
	}
}

func TestSameDocumentHistory(t *testing.T) {
	var hits atomic.Int32
	spa := fixture(t, "spa.html")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		spa(w, r)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowExternal: true})
	first := do(t, s, Action{Op: "open", URL: "/"})
	push := controlRef(t, first, "button", "Push")
	p := do(t, s, Action{Op: "click", Ref: push})
	if p.URL != ts.URL+"/folder/next" || p.Title != "SecurityError" || !strings.Contains(p.Text, "next|/folder/next|#topic|2") {
		t.Fatalf("push: %+v", p)
	}
	p = do(t, s, Action{Op: "click", Selector: "#back"})
	if p.URL != ts.URL+"/home" || !strings.Contains(p.Text, "start|/home||2|hash") {
		t.Fatalf("script back: %+v", p)
	}
	p = do(t, s, Action{Op: "forward"})
	if controlRef(t, p, "button", "Push") != push || !strings.Contains(p.Text, "next|/folder/next|#topic|2|hash") || hits.Load() != 1 {
		t.Fatalf("forward lost live document: %+v", p)
	}
	p = do(t, s, Action{Op: "reload"})
	if hits.Load() != 2 || !strings.Contains(p.Text, "next|/folder/next|#topic|2") {
		t.Fatalf("reload lost state: %+v", p)
	}
	do(t, s, Action{Op: "back"})
	do(t, s, Action{Op: "click", Selector: "#branch"})
	if _, err := s.Forward(t.Context()); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("stale forward branch: %v", err)
	}
}

func TestScrollDispatch(t *testing.T) {
	s, first := openFixture(t, "scroll.html")
	p, err := s.Scroll(t.Context(), "down", 720)
	if err != nil || p.Title != "720" || p.Text != "Loaded" || p.ScrollY != 720 {
		t.Fatalf("window scroll: %+v %v", p, err)
	}
	p = do(t, s, Action{Op: "scroll", Ref: first.Landmarks[0].Ref, Amount: 50})
	if p.Text != "Feed 50" || p.ScrollY != 720 {
		t.Fatalf("element scroll: %+v", p)
	}
	p = do(t, s, Action{Op: "scroll", Direction: "up", Amount: 1000})
	if p.Title != "0" || p.ScrollY != 0 || p.Text != "Feed 50" {
		t.Fatalf("scroll to start: %+v", p)
	}
}
