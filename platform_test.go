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

func TestIntl(t *testing.T) {
	s, p := openFixture(t, "intl.html")
	if len(p.Warnings) > 0 {
		t.Fatalf("page failed: %+v", p)
	}
	for selector, want := range map[string]string{
		"#order":    "file1,File2,file10|0|true|true",
		"#prices":   "1.234,57 €|minusSign,integer,group,integer,decimal,fraction,literal,currency|36%|0|1.01",
		"#dates":    "en-GB|01:59|03:00|03|January 1, 2026|janvier 1970",
		"#relative": "gestern, heute und in 2 Tagen|UTC",
		"#invalid":  "RangeError|RangeError|TypeError|RangeError",
	} {
		if got := do(t, s, Action{Op: "snapshot", Selector: selector}).Text; got != want {
			t.Errorf("%s: got %q, want %q", selector, got, want)
		}
	}
}

func TestQueuedMessageRevealsElement(t *testing.T) {
	s, _ := openFixture(t, "observed-message.html")
	p := do(t, s, Action{Op: "wait", MS: 40})
	if p.Text != "ready|40|false,true|0,42" || len(p.Warnings) != 0 {
		t.Fatalf("delayed message and visibility changes: %+v", p)
	}
}

func TestRenderReplyFromDetachedDocument(t *testing.T) {
	s, _ := openFixture(t, "render-reply.html")
	do(t, s, Action{Op: "waitFor", Selector: "article strong", Timeout: 1000})
	p := do(t, s, Action{Op: "snapshot", Selector: "article"})
	if p.Text != "Go & JS 1 < 2" || len(p.Warnings) != 0 {
		t.Fatalf("rendered reply: %+v", p)
	}
}

func TestDOMUpdate(t *testing.T) {
	s, p := openFixture(t, "dom-update.html")
	ref := controlRef(t, p, "button", "Move")
	do(t, s, Action{Op: "click", Ref: ref})
	p = do(t, s, Action{Op: "snapshot", Selector: "main.ready.active.selected[data-route-name=inbox]:not([data-old])"})
	if p.Text != "Ready Move" || controlRef(t, p, "button", "Move") != ref {
		t.Fatalf("fragment insertion: %+v", p)
	}
	p = do(t, s, Action{Op: "click", Ref: ref})
	if p.Title != "done|currentPage,routeName|ready|ready|active|selected" || len(p.Warnings) != 0 {
		t.Fatalf("moved listener and live attributes: %+v", p)
	}
}

func TestScriptWarnings(t *testing.T) {
	_, p := openFixture(t, "script-warnings.html")
	warnings := strings.Join(p.Warnings, " ")
	if p.Title != "Safe" || !strings.Contains(warnings, "missing method missingAPI") ||
		strings.Count(warnings, "MissingWidget is not defined") != 1 || !strings.Contains(warnings, "https://cdn.example") {
		t.Fatalf("script diagnostics: %+v", p)
	}
	checkRedaction(t, p, "private")
}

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
	p = do(t, s, Action{Op: "scroll", Ref: first.Landmarks[0].Ref, Amount: 50, Steps: 3})
	if p.Text != "Feed 150" || p.ScrollY != 720 {
		t.Fatalf("element scroll: %+v", p)
	}
	p = do(t, s, Action{Op: "scroll", Direction: "up", Amount: 1000})
	if p.Title != "0" || p.ScrollY != 0 || p.Text != "Feed 150" {
		t.Fatalf("scroll to start: %+v", p)
	}
	p = do(t, s, Action{Op: "click", Selector: "#feed"})
	if p.ScrollY != 0 || p.Text != "Feed 720" {
		t.Fatalf("scrollIntoView should move only the feed: %+v", p)
	}
}

func TestScrollStepsAwaitFeed(t *testing.T) {
	var requests atomic.Int32
	mux := http.NewServeMux()
	mux.Handle("/", http.FileServer(http.Dir("test-data")))
	mux.HandleFunc("/feed", func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		page := r.URL.Query().Get("page")
		if page == "9" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		io.WriteString(w, `{"item":"Feed item `+page+`"}`)
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	s := start(t, Config{Origin: server.URL, Viewport: Viewport{Height: 500}})
	do(t, s, Action{Op: "open", URL: "/"})

	scroll := func(direction string, amount, steps int) Snapshot {
		t.Helper()
		return do(t, s, Action{Op: "scroll", Selector: "#items", Direction: direction, Amount: amount, Steps: steps})
	}
	if p := scroll("down", 499, 1); requests.Load() != 0 || strings.Count(p.Text, "Feed item ") != 3 {
		t.Fatalf("partial scroll loaded more posts: %s", p.Text)
	}
	if p := scroll("down", 1, 1); requests.Load() != 1 || !strings.Contains(p.Text, "Feed item 4") {
		t.Fatalf("reaching the bottom failed to load one post: %s", p.Text)
	}
	if p := scroll("down", 100, 1); requests.Load() != 1 || strings.Count(p.Text, "Feed item ") != 4 {
		t.Fatalf("partial scroll into the next batch loaded more posts: %s", p.Text)
	}
	if p := do(t, s, Action{Op: "click", Selector: "#xhr"}); requests.Load() != 2 || !strings.Contains(p.Text, "Feed item 5") {
		t.Fatalf("Load more should append one post: %s", p.Text)
	}
	p := scroll("bottom", 0, 3)
	if requests.Load() != 5 || !strings.Contains(p.Text, "Feed item 8") || p.ScrollY != 0 || p.PendingRequests != 0 {
		t.Fatalf("scrolling after Load more: %d requests, %s", requests.Load(), p.Text)
	}
	before := do(t, s, Action{Op: "snapshot", Selector: "#items"})
	scroll("bottom", 0, 5)
	after := do(t, s, Action{Op: "snapshot", Selector: "#items"})
	if requests.Load() != 6 || after.Text != before.Text {
		t.Fatalf("empty response changed the feed or triggered another request: %d requests, %s", requests.Load(), after.Text)
	}
}

func TestScrollStepsStopOnNavigation(t *testing.T) {
	s, _ := openFixture(t, "scroll-navigation.html")
	p := do(t, s, Action{Op: "scroll", Direction: "down", Amount: 100, Steps: 3})
	if !strings.HasSuffix(p.URL, "/next") || p.ScrollY != 0 {
		t.Fatalf("scroll continued on the new document: %+v", p)
	}
}

func TestCustomElementReactionsAndFrames(t *testing.T) {
	s, _ := openFixture(t, "reactions.html")
	p := do(t, s, Action{Op: "wait", MS: 31})
	if p.Text != "new removed adopted adopted new/read parsed created defined AbortError 16 between 16" || len(p.Warnings) != 0 {
		t.Fatalf("upgrade, callbacks and frame order: %+v", p)
	}
	if got := do(t, s, Action{Op: "wait", MS: 1}); got.Text != p.Text+" done" {
		t.Fatalf("resumed animation: %+v", got)
	}
}

func TestScriptErrorEvents(t *testing.T) {
	s, _ := openFixture(t, "error-events.html")
	p := do(t, s, Action{Op: "wait", MS: 1})
	if p.Text != "TypeError early unhandled caught handled RangeError" || len(p.Warnings) != 0 {
		t.Fatalf("error delivery: %+v", p)
	}
}

func TestDetachedParsing(t *testing.T) {
	_, p := openFixture(t, "parse-documents.html")
	if p.Text != "Hello & bye Unread" || p.Title != "Inert" || len(p.Warnings) != 0 {
		t.Fatalf("parsed documents: %+v", p)
	}
}

func TestBlockedDatabaseUpgrade(t *testing.T) {
	_, p := openFixture(t, "database-upgrade.html")
	if p.Text != "1→2 blocked AbortError 1:inbox 0" || len(p.Warnings) != 0 {
		t.Fatalf("aborted schema upgrade and deletion: %+v", p)
	}
}
