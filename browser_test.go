package domwisp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"
)

func start(t *testing.T, cfg Config) *Session {
	t.Helper()
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func do(t *testing.T, s *Session, a Action) Snapshot {
	t.Helper()
	page, err := s.Do(t.Context(), a)
	if err != nil {
		t.Fatalf("%s: %v", a.Op, err)
	}
	return page
}

func fixture(t *testing.T, name string, replacements ...string) http.HandlerFunc {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("test-data", "browser", name))
	if err != nil {
		t.Fatal(err)
	}
	body := strings.NewReplacer(replacements...).Replace(string(data))
	return func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, body)
	}
}

func openFixture(t *testing.T, name string, replacements ...string) (*Session, Snapshot) {
	t.Helper()
	ts := httptest.NewServer(fixture(t, name, replacements...))
	t.Cleanup(ts.Close)
	s := start(t, Config{Origin: ts.URL})
	return s, do(t, s, Action{Op: "open", URL: "/"})
}

func controlRef(t *testing.T, page Snapshot, kind, label string) int {
	t.Helper()
	ref, err := page.Find(kind, label)
	if err != nil {
		t.Fatalf("find %s %q: %v", kind, label, err)
	}
	return ref
}

func checkRedaction(t *testing.T, page Snapshot, secrets ...string) {
	t.Helper()
	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range secrets {
		if bytes.Contains(raw, []byte(secret)) {
			t.Errorf("snapshot exposed %q", secret)
		}
	}
}

func TestLoginAndResume(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", fixture(t, "login.html"))
	mux.HandleFunc("GET /login.js", fixture(t, "login.js"))
	mux.HandleFunc("POST /auth", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("user") != "example" || r.FormValue("pass") != "sample-password" ||
			r.FormValue("csrf") != "secretToken" || r.FormValue("action") != "login" {
			http.Error(w, "bad form", 400)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "secretCookie", HttpOnly: true, Path: "/account"})
		http.Redirect(w, r, "/account?code=private", 303)
	})
	account := fixture(t, "account.html")
	mux.HandleFunc("GET /account", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "secretCookie" {
			http.Error(w, "signed out", 401)
			return
		}
		account(w, r)
	})
	mux.HandleFunc("GET /logout", func(w http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("session"); err == nil {
			t.Error("cookie escaped /account")
		}
		http.SetCookie(w, &http.Cookie{Name: "session", MaxAge: -1, Path: "/account"})
		io.WriteString(w, "Bye")
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	cfg := Config{Origin: ts.URL, AllowPost: true, Profile: filepath.Join(t.TempDir(), "user.profile"), Key: bytes.Repeat([]byte{1}, 32)}
	s := start(t, cfg)
	page := do(t, s, Action{Op: "open", URL: "/login"})
	user := controlRef(t, page, "text", "Username")
	password := controlRef(t, page, "password", "Password")
	login := controlRef(t, page, "button", "Log in")
	page = do(t, s, Action{Op: "fill", Ref: user, Value: "example"})
	if !strings.Contains(page.Text, "Ready") {
		t.Fatalf("missing input event: %+v", page)
	}
	page = do(t, s, Action{Op: "fill", Ref: password, Value: "sample-password"})
	checkRedaction(t, page, "csrf", "secretToken", "sample-password", "example")
	page = do(t, s, Action{Op: "click", Ref: login})
	if page.Status != 200 || page.URL != ts.URL+"/account" || len(page.Controls) != 1 || page.Controls[0].Href != ts.URL+"/account/details" {
		t.Fatalf("login failed: %+v", page)
	}
	if _, err := s.Click(t.Context(), login); !errors.Is(err, ErrTarget) {
		t.Fatalf("login ref after navigation: %v", err)
	}
	if p, err := s.Reload(t.Context()); err != nil || p.URL != page.URL || p.Status != 200 {
		t.Fatalf("reload after login redirect: %+v %v", p, err)
	}
	s.Close()
	info, err := os.Stat(cfg.Profile)
	if err != nil || info.Mode().Perm()&0077 != 0 {
		t.Fatal("missing or public profile", err)
	}
	bad := cfg
	bad.Origin = "https://other.example"
	if _, err := New(bad); err == nil {
		t.Fatal("accepted wrong origin")
	}
	bad = cfg
	bad.Key = make([]byte, 32)
	if _, err := New(bad); err == nil {
		t.Fatal("accepted wrong key")
	}
	other := start(t, Config{Origin: ts.URL})
	if do(t, other, Action{Op: "open", URL: "/account"}).Status != 401 {
		t.Fatal("sessions mixed")
	}
	withoutCookies := cfg
	withoutCookies.Browser.CookiesEnabled = new(false)
	s = start(t, withoutCookies)
	if do(t, s, Action{Op: "open", URL: "/account"}).Status != 401 {
		t.Fatal("sent saved cookies while disabled")
	}
	do(t, s, Action{Op: "open", URL: "/logout"})
	s.Close()
	s = start(t, cfg)
	if do(t, s, Action{Op: "open", URL: "/account"}).Status != 200 {
		t.Fatal("failed to resume")
	}
	do(t, s, Action{Op: "open", URL: "/logout"})
	s.Close()
	s = start(t, cfg)
	if do(t, s, Action{Op: "open", URL: "/account"}).Status != 401 {
		t.Fatal("logout did not persist")
	}
}

func TestURLSearchParamsFetch(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /app/form", fixture(t, "url.html"))
	mux.HandleFunc("POST /submit", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.Header.Get("Content-Type") != "application/x-www-form-urlencoded;charset=UTF-8" ||
			r.URL.RawQuery != "source=page&count=2" || string(body) != "tag=c%2B%2B&tag=two+words&city=Montr%C3%A9al" {
			t.Errorf("unexpected submission: %s %s %s %v", r.URL, r.Header.Get("Content-Type"), body, err)
		}
		io.WriteString(w, "received")
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowPost: true})
	page := do(t, s, Action{Op: "open", URL: "/app/form?next=%2Fa%3Fb%3D1"})
	if page.Title != ts.URL+"/submit?lang=fr&next=%2Fa%3Fb%3D1&tag=c%23" || page.Text != "received" {
		t.Fatalf("URL query synchronization: %+v", page)
	}
}

func TestNavigationHistory(t *testing.T) {
	history := fixture(t, "history.html")
	blocked := fixture(t, "blocked-redirect.html")
	var visits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			if r.URL.Query().Get("id") != "123" {
				t.Error("history lost the query")
			}
			visits.Add(1)
			history(w, r)
		case "/blocked":
			blocked(w, r)
		default:
			io.WriteString(w, r.URL.Path)
		}
	}))
	defer ts.Close()
	ctx := t.Context()
	s := start(t, Config{Origin: ts.URL})
	do(t, s, Action{Op: "open", URL: "/a?id=123"})
	do(t, s, Action{Op: "click", Selector: "a"})
	if p, err := s.Back(ctx); err != nil || visits.Load() != 2 || p.URL != ts.URL+"/a" {
		t.Fatalf("back: %+v %v", p, err)
	}
	p, err := s.Reload(ctx)
	if err != nil || visits.Load() != 3 || p.URL != ts.URL+"/a" {
		t.Fatalf("reload: %+v %v", p, err)
	}
	next := controlRef(t, p, "link", "Next")
	if _, err := s.Open(ctx, "/blocked"); !errors.Is(err, ErrOrigin) {
		t.Fatalf("blocked redirect: %v", err)
	}
	if p := do(t, s, Action{Op: "snapshot"}); controlRef(t, p, "link", "Next") != next {
		t.Fatalf("failed navigation replaced current page: %+v", p)
	}
	if p, err := s.Forward(ctx); err != nil || p.Text != "/b" {
		t.Fatalf("lost forward history: %+v %v", p, err)
	}
	do(t, s, Action{Op: "back"})
	if _, err := s.Back(ctx); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("reload added a history entry: %v", err)
	}
	do(t, s, Action{Op: "open", URL: "/c"})
	if _, err := s.Forward(ctx); !errors.Is(err, ErrNoHistory) {
		t.Fatalf("new navigation kept the old branch: %v", err)
	}
}

func TestHistorySkipsPostResponses(t *testing.T) {
	post := fixture(t, "post.html")
	var submissions atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			submissions.Add(1)
			io.WriteString(w, "sent")
			return
		}
		post(w, r)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowPost: true})
	form := do(t, s, Action{Op: "open", URL: "/form"})
	do(t, s, Action{Op: "click", Selector: "button"})
	if _, err := s.Reload(t.Context()); !errors.Is(err, ErrPostReplay) {
		t.Fatalf("reload after POST: %v", err)
	}
	do(t, s, Action{Op: "open", URL: "/inbox"})
	if p := do(t, s, Action{Op: "back"}); p.URL != form.URL {
		t.Fatalf("back after POST: %+v", p)
	}
	if p := do(t, s, Action{Op: "forward"}); p.URL != ts.URL+"/inbox" || submissions.Load() != 1 {
		t.Fatalf("forward after POST: %+v, submission requests: %d", p, submissions.Load())
	}
}

func TestInsertedLinkKeepsRefAfterTimer(t *testing.T) {
	load := fixture(t, "fetch-link.html")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data":
			io.WriteString(w, `{"href":"/next"}`)
		case "/next":
			io.WriteString(w, "Done")
		default:
			load(w, r)
		}
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	do(t, s, Action{Op: "open", URL: "/"})
	p := do(t, s, Action{Op: "click", Selector: "button"})
	if len(p.Controls) != 2 {
		t.Fatalf("expected the button and fetched link before the timer: %+v", p.Controls)
	}
	next := controlRef(t, p, "link", "Next")
	p = do(t, s, Action{Op: "wait", MS: 25})
	if len(p.Controls) != 1 || p.Controls[0].Ref != next {
		t.Fatalf("after timer: %+v", p)
	}
	if do(t, s, Action{Op: "click", Ref: next}).URL != ts.URL+"/next" {
		t.Fatal("could not follow the inserted link")
	}
}

func TestSnapshotPagination(t *testing.T) {
	prefix := strings.Repeat("界", 5333) // One byte remains before the four-byte emoji.
	want := prefix + "🙂 café 最後"
	s, first := openFixture(t, "pagination.html", "{{prefix}}", prefix)
	if first.Text != prefix || !first.HasMore || first.TotalLength != utf8.RuneCountInString(want) {
		t.Fatalf("first page: %d bytes, total %d, more %v", len(first.Text), first.TotalLength, first.HasMore)
	}
	next := do(t, s, Action{Op: "snapshot", Offset: first.Offset + first.Limit, Limit: 2})
	last := do(t, s, Action{Op: "snapshot", Offset: next.Offset + next.Limit})
	if next.Text != "🙂 " || !next.HasMore || last.HasMore || first.Text+next.Text+last.Text != want {
		t.Fatalf("pagination lost text at the boundary: %q, %q", next.Text, last.Text)
	}
	end := do(t, s, Action{Op: "snapshot", Offset: first.TotalLength})
	if end.Text != "" || end.HasMore {
		t.Fatalf("expected end of text, got %+v", end)
	}
}

func TestScopedSnapshot(t *testing.T) {
	s, page := openFixture(t, "scope.html")
	save := controlRef(t, page, "button", "Save")
	scoped := do(t, s, Action{Op: "snapshot", Selector: "article", Offset: 4, Limit: 3})
	if scoped.Text != "Sav" || scoped.TotalLength != len("One Save") || !scoped.HasMore ||
		len(scoped.Controls) != 1 || scoped.Controls[0].Ref != save {
		t.Fatalf("scoped snapshot: %+v", scoped)
	}
	for _, selector := range []string{"#private", "#draft"} {
		if _, err := s.Do(t.Context(), Action{Op: "snapshot", Selector: selector}); !errors.Is(err, ErrTarget) {
			t.Fatalf("scope %q: %v", selector, err)
		}
	}
	do(t, s, Action{Op: "snapshot", Ref: controlRef(t, page, "button", "Outside")})
	if p := do(t, s, Action{Op: "click", Ref: save}); p.Title != "Saved" {
		t.Fatalf("lost control across scopes: %+v", p)
	}
}

func TestDiscoveredSelectors(t *testing.T) {
	s, compact := openFixture(t, "selectors.html")
	page := do(t, s, Action{Op: "snapshot", Selectors: true})
	if len(page.Landmarks) != 2 || len(page.Controls) != 5 || len(compact.Controls) != len(page.Controls) {
		t.Fatalf("discovery: %+v", page)
	}
	for i, c := range page.Controls {
		if compact.Controls[i].Selector != "" || c.Selector == "" || compact.Controls[i].Ref != c.Ref {
			t.Fatalf("control changed across modes: %+v, %+v", compact.Controls[i], c)
		}
		match := do(t, s, Action{Op: "snapshot", Selector: c.Selector})
		if len(match.Controls) != 1 || match.Controls[0].Ref != c.Ref {
			t.Fatalf("selector %q did not resolve to ref %d", c.Selector, c.Ref)
		}
	}
	for _, landmark := range page.Landmarks {
		article := do(t, s, Action{Op: "snapshot", Selector: landmark.Selector})
		if len(article.Landmarks) != 1 || article.Landmarks[0].Ref != landmark.Ref {
			t.Fatalf("selector %q did not resolve to landmark %d", landmark.Selector, landmark.Ref)
		}
	}
}

func TestQueryPaginationSkipsHiddenMatches(t *testing.T) {
	s, _ := openFixture(t, "selectors.html")
	first := do(t, s, Action{Op: "query", Selector: "button#save", Limit: 1})
	if first.TotalLength != 2 || !first.HasMore || len(first.Matches) != 1 || first.Matches[0].Text != "First" {
		t.Fatalf("first visible match: %+v", first)
	}
	second := do(t, s, Action{Op: "query", Selector: "button#save", Offset: first.Offset + first.Limit, Limit: 1, Selectors: true})
	if second.HasMore || len(second.Matches) != 1 ||
		second.Matches[0].Text != "Second" || second.Matches[0].Attributes["id"] != "save" {
		t.Fatalf("second visible match: %+v", second)
	}
	if p := do(t, s, Action{Op: "click", Selector: second.Matches[0].Selector}); p.Title != "Saved" {
		t.Fatalf("clicked the wrong result: %+v", p)
	}
}

func TestScopedQueryRefs(t *testing.T) {
	s, page := openFixture(t, "query.html")
	ctx := t.Context()
	if len(page.Landmarks) != 1 {
		t.Fatalf("missing query scope: %+v", page.Landmarks)
	}
	nav := page.Landmarks[0]
	result, err := s.QueryWithin(ctx, nav.Ref, "nav, span, button")
	if err != nil || result.TotalLength != 2 || len(result.Matches) != 2 ||
		result.Matches[0].Text != "More" || result.Matches[1].Ref != controlRef(t, page, "button", "Save") {
		t.Fatalf("scoped matches: %+v %v", result, err)
	}
	more := result.Matches[0]
	if nav.Selector != "" || more.Selector != "" || more.Ref == 0 {
		t.Fatalf("compact refs: %+v, %+v", nav, more)
	}
	if p := do(t, s, Action{Op: "html", Ref: more.Ref}); !strings.Contains(p.HTML, "More") || strings.Contains(p.HTML, "Outside") {
		t.Fatalf("HTML by query ref: %q", p.HTML)
	}
	if p := do(t, s, Action{Op: "click", Ref: more.Ref}); p.Title != "Opened" {
		t.Fatalf("click by query ref: %+v", p)
	}
	if _, err := s.QueryWithin(ctx, more.Ref, "*"); !errors.Is(err, ErrTarget) {
		t.Fatalf("detached scope: %v", err)
	}
	do(t, s, Action{Op: "reload"})
	if _, err := s.QueryWithin(ctx, nav.Ref, "span"); !errors.Is(err, ErrTarget) {
		t.Fatalf("old landmark after reload: %v", err)
	}
}

func TestInspectionRedactsPrivateState(t *testing.T) {
	s, _ := openFixture(t, "inspection.html")
	do(t, s, Action{Op: "fill", Selector: "input[type=password]", Value: "private"})
	checkRedaction(t, do(t, s, Action{Op: "query", Selector: "*", Selectors: true}), "private")
	checkRedaction(t, do(t, s, Action{Op: "html"}), "private")
	if _, err := s.HTML(t.Context(), "#draft"); !errors.Is(err, ErrTarget) {
		t.Fatalf("scoped HTML exposed draft: %v", err)
	}
	if p := do(t, s, Action{Op: "click", Selector: "button"}); p.Title != "Intact" {
		t.Fatal("inspection changed the form")
	}
}

func TestScopedHTMLPagination(t *testing.T) {
	s, page := openFixture(t, "inspection.html")
	whole := do(t, s, Action{Op: "html", Selector: "a"})
	prefix, _, found := strings.Cut(whole.HTML, "🍵")
	if !found || !strings.Contains(prefix, page.URL+"help") ||
		!strings.Contains(prefix, "Café &amp;") || strings.Contains(whole.HTML, "password") {
		t.Fatalf("expected only the help link: %q", whole.HTML)
	}
	first := do(t, s, Action{Op: "html", Selector: "a", Limit: utf8.RuneCountInString(prefix)})
	last := do(t, s, Action{Op: "html", Selector: "a", Offset: first.Offset + first.Limit})
	if !first.HasMore || last.HasMore || first.HTML != prefix || first.HTML+last.HTML != whole.HTML {
		t.Fatalf("HTML split at the wrong character: %q, %q", first.HTML, last.HTML)
	}
}

func TestWaitForDynamicElement(t *testing.T) {
	s, _ := openFixture(t, "transient.html")
	ctx := t.Context()
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.WaitFor(canceled, "#ready", time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled wait: %v", err)
	}
	if _, err := s.WaitFor(ctx, "#ready", 99*time.Millisecond); !errors.Is(err, ErrWaitTimeout) {
		t.Fatalf("early wait: %v", err)
	}
	p, err := s.WaitFor(ctx, "body > #ready", time.Second)
	if err != nil || p.Text != "Ready" {
		t.Fatalf("missed transient element: %+v %v", p, err)
	}
	if p := do(t, s, Action{Op: "wait", MS: 1}); p.Text != "" || len(p.Warnings) != 0 {
		t.Fatalf("timer after match: %+v", p)
	}
}

func TestSelectorTargetsLiveDocument(t *testing.T) {
	s, page := openFixture(t, "click.html")
	if len(page.Controls) != 1 || !page.Controls[0].Disabled {
		t.Fatalf("only the disabled button should be listed: %+v", page.Controls)
	}
	for selector, want := range map[string]error{
		"#hidden": ErrTarget, "#disabled": ErrTarget, "#missing": ErrTarget,
		"[": ErrSelector, "button": ErrAmbiguous,
	} {
		if _, err := s.ClickSelector(t.Context(), selector); !errors.Is(err, want) {
			t.Fatalf("click %q: %v", selector, err)
		}
	}
	if p, err := s.ClickSelector(t.Context(), "#custom"); err != nil || p.Title != "Opened" {
		t.Fatalf("listener outside snapshot controls: %+v %v", p, err)
	}
}

func TestEditableShortcut(t *testing.T) {
	s, _ := openFixture(t, "editor.html")
	ctx := t.Context()
	if _, err := s.FillSelector(ctx, "#locked", "x"); !errors.Is(err, ErrTarget) {
		t.Fatalf("read-only edit: %v", err)
	}
	const message = "<b>private</b>"
	p, err := s.FillSelector(ctx, "#draft", message)
	if err != nil || p.Title != "Editing" || strings.Contains(p.Text, "private") {
		t.Fatalf("editor: %+v %v", p, err)
	}
	send := controlRef(t, p, "button", "Send")
	do(t, s, Action{Op: "fill", Selector: "#draft", Value: "blocked"})
	p, err = s.Press(ctx, "Control+Enter")
	if err != nil || p.Title != message {
		t.Fatalf("shortcut: %+v %v", p, err)
	}
	if p := do(t, s, Action{Op: "click", Ref: send}); strings.Contains(p.Text, "Send") || len(p.Warnings) != 0 {
		t.Fatalf("send button remained after clearing draft: %+v", p)
	}
}

func TestKeyboardFormSubmission(t *testing.T) {
	form := fixture(t, "keyboard.html")
	var submits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/send" {
			submits.Add(1)
			fmt.Fprintf(w, "%s/%s", r.FormValue("country"), r.FormValue("action"))
			return
		}
		form(w, r)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	ctx := t.Context()
	p := do(t, s, Action{Op: "open", URL: "/"})
	country := controlRef(t, p, "select", "country")
	option := func(page Snapshot, value string) Option {
		t.Helper()
		for _, c := range page.Controls {
			if c.Ref != country {
				continue
			}
			for _, o := range c.Options {
				if o.Value == value {
					return o
				}
			}
		}
		t.Fatalf("missing country option %q", value)
		return Option{}
	}
	if !option(p, "FR").Disabled {
		t.Fatal("option in disabled group is enabled")
	}
	p, err := s.Select(ctx, country, "US")
	if err != nil || p.Title != "US changed" || !option(p, "US").Selected {
		t.Fatalf("selection: %+v %v", p, err)
	}
	if _, err := s.SelectOption(ctx, "select", "FR"); !errors.Is(err, ErrTarget) {
		t.Fatalf("disabled choice: %v", err)
	}
	do(t, s, Action{Op: "press", Key: "Tab"})
	if p := do(t, s, Action{Op: "press", Key: "Enter"}); p.Title != "Missing name" || submits.Load() != 0 {
		t.Fatalf("canceled Enter: %+v", p)
	}
	do(t, s, Action{Op: "press", Key: "A"})
	if p := do(t, s, Action{Op: "press", Key: "Enter"}); p.Text != "US/save" || submits.Load() != 1 {
		t.Fatalf("submit: %+v (%d requests)", p, submits.Load())
	}
}

func TestPolicy(t *testing.T) {
	var calls atomic.Int32
	blocked := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { calls.Add(1) }))
	defer blocked.Close()
	policy := fixture(t, "policy.html", "{{origin}}", blocked.URL)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			calls.Add(1)
			return
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, blocked.URL, 307)
			return
		}
		policy(w, r)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	for _, raw := range []string{"file:///etc/passwd", "/redirect", blocked.URL, "http://user@" + strings.TrimPrefix(ts.URL, "http://")} {
		if _, err := s.Do(t.Context(), Action{Op: "open", URL: raw}); !errors.Is(err, ErrOrigin) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	page := do(t, s, Action{Op: "open", URL: "/"})
	for _, test := range []struct {
		kind, label string
		want        error
	}{
		{"link", "Off site", ErrOrigin},
		{"button", "Send", ErrPost},
		{"button", "Other", ErrOrigin},
	} {
		ref := controlRef(t, page, test.kind, test.label)
		if _, err := s.Click(t.Context(), ref); !errors.Is(err, test.want) {
			t.Fatalf("click %q: got %v, want %v", test.label, err, test.want)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("blocked request reached server")
	}
}

func TestInterrupt(t *testing.T) {
	loop := fixture(t, "interrupt.html")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop" {
			loop(w, r)
			return
		}
		io.WriteString(w, "ok")
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	ctx, cancel := context.WithTimeout(t.Context(), 150*time.Millisecond)
	defer cancel()
	if _, err := s.Do(ctx, Action{Op: "open", URL: "/loop"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("%v", err)
	}
	if do(t, s, Action{Op: "open", URL: "/"}).Text != "ok" {
		t.Fatal("could not recover")
	}
}

func TestDocumentCookie(t *testing.T) {
	mux := http.NewServeMux()
	login := fixture(t, "cookies.html")
	mux.HandleFunc("/app/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "private", HttpOnly: true})
		login(w, r)
	})
	mux.HandleFunc("/app/check", func(w http.ResponseWriter, r *http.Request) {
		sid, sidErr := r.Cookie("sid")
		pref, prefErr := r.Cookie("pref")
		if sidErr != nil || prefErr != nil || sid.Value != "private" || pref.Value != "blue" || len(r.Cookies()) != 2 {
			http.Error(w, "bad cookies", 400)
			return
		}
		io.WriteString(w, "ok")
	})
	ts := httptest.NewServer(mux)
	defer ts.Close()
	cfg := Config{Origin: ts.URL, Profile: filepath.Join(t.TempDir(), "app.profile"), Key: make([]byte, 32)}
	s := start(t, cfg)
	if p := do(t, s, Action{Op: "open", URL: "/app/login"}); p.Title != "pref=blue" {
		t.Fatalf("unexpected JS cookie view: %+v", p)
	}
	s.Close()
	s = start(t, cfg)
	if do(t, s, Action{Op: "open", URL: "/app/check"}).Status != 200 {
		t.Fatal("cookie scope or attributes lost")
	}
}

func TestFormCancellationAndErrors(t *testing.T) {
	form := fixture(t, "cancel-submit.html")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			t.Error("cancelled form reached the server")
		}
		form(w, r)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowPost: true})
	do(t, s, Action{Op: "open", URL: "/"})
	p := do(t, s, Action{Op: "click", Selector: "button"})
	if len(p.Warnings) == 0 || strings.Contains(strings.Join(p.Warnings, " "), "private") {
		t.Fatalf("missing or unredacted warning: %v", p.Warnings)
	}
}

func TestMessaging(t *testing.T) {
	mux := http.NewServeMux()
	login := fixture(t, "start.html")
	mux.HandleFunc("GET /start", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "cookie-secret", Path: "/", HttpOnly: true})
		login(w, r)
	})
	mux.HandleFunc("GET /inbox", fixture(t, "inbox.html"))
	var sends atomic.Int32
	mux.HandleFunc("POST /messages", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			return
		}
		if r.Header.Get("Authorization") != "Bearer local-secret" || r.Header.Get("Cookie") != "sid=cookie-secret" ||
			r.Header.Get("Content-Type") != "application/json" || string(raw) != `{"reply":"Tomorrow"}` {
			http.Error(w, "invalid message", 400)
			return
		}
		sends.Add(1)
		w.WriteHeader(http.StatusCreated)
	})
	site := httptest.NewServer(mux)
	defer site.Close()
	cfg := Config{Origin: site.URL, Profile: filepath.Join(t.TempDir(), "messages.profile"), Key: bytes.Repeat([]byte{7}, 32), AllowPost: true}
	ctx := t.Context()
	s := start(t, cfg)
	page, err := s.Open(ctx, "/start")
	if err != nil || page.Title != "Draft" {
		t.Fatalf("tab state: %+v %v", page, err)
	}
	s.Close()
	raw, err := os.ReadFile(cfg.Profile)
	if err != nil || bytes.Contains(raw, []byte("secret")) {
		t.Fatalf("profile not encrypted: %v", err)
	}
	s = start(t, cfg)
	page, err = s.Open(ctx, "/inbox")
	if err != nil || page.Title != "Inbox" {
		t.Fatalf("resumed: %+v %v", page, err)
	}
	reply := controlRef(t, page, "textarea", "Reply")
	page, err = s.Fill(ctx, reply, "Tomorrow")
	if err != nil || strings.Contains(page.Text, "Tomorrow") {
		t.Fatal("fill failed or draft exposed")
	}
	send := controlRef(t, page, "button", "Send")
	page, err = s.Click(ctx, send)
	if err != nil || page.Title != "Sent" || sends.Load() != 1 {
		t.Fatalf("reply: %+v %v", page, err)
	}
}

func TestIndexedDBProfileAndRollback(t *testing.T) {
	server := httptest.NewServer(fixture(t, "indexeddb.html"))
	t.Cleanup(server.Close)
	cfg := Config{Origin: server.URL, Profile: filepath.Join(t.TempDir(), "profile"), Key: bytes.Repeat([]byte{1}, 32)}
	session := start(t, cfg)
	if p := do(t, session, Action{Op: "open", URL: "/write"}); p.Text != "Rolled back ConstraintError" || len(p.Warnings) > 0 {
		t.Fatalf("transaction: %+v", p)
	}
	session.Close()
	data, err := os.ReadFile(cfg.Profile)
	if err != nil || bytes.Contains(data, []byte("draft-secret")) {
		t.Fatalf("encrypted profile: %v", err)
	}
	if p := do(t, start(t, cfg), Action{Op: "open", URL: "/read"}); p.Text != "2:next|1:go" || len(p.Warnings) > 0 {
		t.Fatalf("restored drafts: %+v", p)
	}
	if p := do(t, start(t, Config{Origin: server.URL}), Action{Op: "open", URL: "/read"}); p.Text != "empty" {
		t.Fatalf("fresh profile: %+v", p)
	}
}
