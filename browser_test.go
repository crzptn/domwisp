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
	"reflect"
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

func TestLoginAndResume(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /login", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<!doctype html><title>Sign in</title>
			<form method="post" action="/auth">
				<input type=hidden name=csrf value=secretToken>
				<label for=user>Username</label><input name=user id=user>
				<label>Password<input type=password name=pass></label>
				<button name=action value=login>Log in</button>
				<button disabled>Disabled</button>
			</form>
			<p hidden>ignore</p><p id=status></p>
			<script src="/login.js"></script>`)
	})
	mux.HandleFunc("GET /login.js", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `document.addEventListener('DOMContentLoaded', () => {
			const input = document.getElementById("user")
			input.addEventListener('input', () => {
				document.querySelector('#status').textContent = 'Ready'
			})
		})`)
	})
	mux.HandleFunc("POST /auth", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("user") != "example" || r.FormValue("pass") != "sample-password" ||
			r.FormValue("csrf") != "secretToken" || r.FormValue("action") != "login" {
			http.Error(w, "bad form", 400)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "secretCookie", HttpOnly: true, Path: "/account"})
		http.Redirect(w, r, "/account?code=private", 303)
	})
	mux.HandleFunc("GET /account", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("session")
		if err != nil || cookie.Value != "secretCookie" {
			http.Error(w, "signed out", 401)
			return
		}
		io.WriteString(w, `<html><a href="/account/details?private">Details</a></html>`)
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
	if len(page.Controls) != 4 || page.Controls[0].Label != "Username" || page.Controls[1].Kind != "password" ||
		page.Controls[1].Label != "Password" || !page.Controls[3].Disabled || strings.Contains(page.Text, "ignore") {
		t.Fatalf("bad snapshot: %+v", page)
	}
	controls := page.Controls
	page = do(t, s, Action{Op: "fill", Ref: controls[0].Ref, Value: "example"})
	if !strings.Contains(page.Text, "Ready") {
		t.Fatalf("missing input event: %+v", page)
	}
	page = do(t, s, Action{Op: "fill", Ref: controls[1].Ref, Value: "sample-password"})
	raw, _ := json.Marshal(page)
	for _, secret := range []string{"secretToken", "sample-password", "example"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatalf("leaked field in %s", raw)
		}
	}
	page = do(t, s, Action{Op: "click", Ref: controls[2].Ref})
	if page.Status != 200 || page.URL != ts.URL+"/account" || len(page.Controls) != 1 || page.Controls[0].Href != ts.URL+"/account/details" {
		t.Fatalf("login failed: %+v", page)
	}
	if _, err := s.Do(t.Context(), Action{Op: "click", Ref: controls[2].Ref}); !errors.Is(err, ErrTarget) {
		t.Fatal("stale control accepted")
	}
	// The login POST redirected to a GET. Only the account page is reloadable.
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

func TestNavigationHistory(t *testing.T) {
	var visits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/a":
			if r.URL.Query().Get("id") != "123" {
				t.Error("history lost the query")
			}
			fmt.Fprintf(w, `<html><title>A%d</title><a href="/b">Next</a></html>`, visits.Add(1))
		case "/blocked":
			io.WriteString(w, `<html><script>location.href = "https://blocked.example/"</script></html>`)
		default:
			io.WriteString(w, r.URL.Path)
		}
	}))
	defer ts.Close()
	ctx := t.Context()
	s := start(t, Config{Origin: ts.URL})
	first := do(t, s, Action{Op: "open", URL: "/a?id=123"})
	do(t, s, Action{Op: "click", Ref: first.Controls[0].Ref})
	if p, err := s.Back(ctx); err != nil || p.Title != "A2" || p.URL != ts.URL+"/a" {
		t.Fatalf("back: %+v %v", p, err)
	}
	if p, err := s.Reload(ctx); err != nil || p.Title != "A3" {
		t.Fatalf("reload: %+v %v", p, err)
	}
	if _, err := s.Open(ctx, "/blocked"); !errors.Is(err, ErrOrigin) {
		t.Fatalf("blocked redirect: %v", err)
	}
	if p := do(t, s, Action{Op: "snapshot"}); p.Title != "A3" {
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
	var submissions atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/submit" {
			submissions.Add(1)
			io.WriteString(w, "sent")
			return
		}
		io.WriteString(w, `<html><form method="post" action="/submit"><button>Send</button></form></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowPost: true})
	form := do(t, s, Action{Op: "open", URL: "/form"})
	do(t, s, Action{Op: "click", Ref: form.Controls[0].Ref})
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

func TestScriptActions(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/data":
			io.WriteString(w, `{"href":"/next"}`)
		case "/next":
			io.WriteString(w, `<html><p>Done</p></html>`)
		default:
			io.WriteString(w, `<!doctype html><button>Load</button>
			<script>
			document.querySelector("button").onclick = async function () {
				const data = await (await fetch('/data')).json()
				this.insertAdjacentHTML('afterend', '<a href="' + data.href + '">Next</a>')
				setTimeout(() => this.remove(), 25)
			}
			</script>`)
		}
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	p := do(t, s, Action{Op: "open", URL: "/"})
	p = do(t, s, Action{Op: "click", Ref: p.Controls[0].Ref})
	if len(p.Controls) != 2 || p.Controls[1].Href != ts.URL+"/next" {
		t.Fatalf("after fetch: %+v", p)
	}
	next := p.Controls[1]
	p = do(t, s, Action{Op: "wait", MS: 25})
	if len(p.Controls) != 1 || !reflect.DeepEqual(p.Controls[0], next) {
		t.Fatalf("after timer: %+v", p)
	}
	if do(t, s, Action{Op: "click", Ref: next.Ref}).URL != ts.URL+"/next" {
		t.Fatal("could not follow the inserted link")
	}
}

func TestSnapshotPagination(t *testing.T) {
	prefix := strings.Repeat("界", 5333)
	want := prefix + "🙂 café 最後"
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<html><p>%s🙂  café</p><p hidden>hidden</p><p>最後</p></html>`, prefix)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	first := do(t, s, Action{Op: "open", URL: "/"})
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><button>Outside</button>
			<article>One <span hidden>secret</span><button onclick="document.title='Saved'">Save</button></article>
			<aside hidden><p id="private">secret</p></aside>
			<div contenteditable><span id="draft">draft</span></div></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	page := do(t, s, Action{Op: "open", URL: "/"})
	scoped := do(t, s, Action{Op: "snapshot", Selector: "article", Offset: 4, Limit: 3})
	if scoped.Text != "Sav" || scoped.TotalLength != len("One Save") || !scoped.HasMore ||
		len(scoped.Controls) != 1 || scoped.Controls[0].Ref != page.Controls[1].Ref {
		t.Fatalf("scoped snapshot: %+v", scoped)
	}
	for selector, want := range map[string]error{
		"#private": ErrTarget, "#draft": ErrTarget, "#missing": ErrTarget,
		"button": ErrAmbiguous, "[": ErrSelector,
	} {
		if _, err := s.Do(t.Context(), Action{Op: "snapshot", Selector: selector}); !errors.Is(err, want) {
			t.Fatalf("scope %q: %v", selector, err)
		}
	}
	do(t, s, Action{Op: "snapshot", Ref: page.Controls[0].Ref})
	if p := do(t, s, Action{Op: "click", Ref: scoped.Controls[0].Ref}); p.Title != "Saved" {
		t.Fatalf("lost control across scopes: %+v", p)
	}
}

func TestWaitForDynamicElement(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><body><script>
			setTimeout(() => Promise.resolve().then(() => {
				document.body.insertAdjacentHTML('beforeend', '<p id="ready">Ready</p>')
			}), 100)
			setTimeout(() => document.getElementById('ready').remove(), 101)
		</script></body></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	ctx := t.Context()
	do(t, s, Action{Op: "open", URL: "/"})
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><div hidden><button id="hidden">Hidden</button></div>
			<button id="disabled" disabled>Disabled</button>
			<div id="custom">More</div><script>
			document.querySelector('#custom').addEventListener('click', () => document.title = 'Opened')
			</script></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	do(t, s, Action{Op: "open", URL: "/"})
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><div id="draft" aria-label="Reply"></div>
			<div id="locked" contenteditable="false"></div>
			<script>
			const draft = document.getElementById("draft")
			draft.contentEditable = "true"
			draft.oninput = () => document.title = "Editing"
			document.addEventListener('keydown', e => {
				if (e.target === draft && e.ctrlKey && e.key === "Enter") {
					e.preventDefault()
					document.title = draft.children.length ? "Parsed HTML" : draft.textContent
				}
			})
			</script></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	ctx := t.Context()
	do(t, s, Action{Op: "open", URL: "/"})
	if _, err := s.FillSelector(ctx, "#locked", "x"); !errors.Is(err, ErrTarget) {
		t.Fatalf("read-only edit: %v", err)
	}
	const message = "<b>private</b>"
	p, err := s.FillSelector(ctx, "#draft", message)
	if err != nil || p.Title != "Editing" || strings.Contains(p.Text, "private") {
		t.Fatalf("editor: %+v %v", p, err)
	}
	p, err = s.Press(ctx, "Control+Enter")
	if err != nil || p.Title != message {
		t.Fatalf("shortcut: %+v %v", p, err)
	}
}

func TestKeyboardFormSubmission(t *testing.T) {
	var submits atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/send" {
			submits.Add(1)
			fmt.Fprintf(w, "%s/%s", r.FormValue("country"), r.FormValue("action"))
			return
		}
		io.WriteString(w, `<html><form action="/send">
			<select name="country"><option value="CA">Canada</option>
				<optgroup disabled><option value="FR">France</option></optgroup>
				<option value="US">United States</option></select>
			<input disabled><input id="user"><button name="action" value="save">Save</button>
			</form><script>
			const country = document.querySelector('select')
			country.oninput = () => document.title = country.value
			country.onchange = () => document.title += ' changed'
			document.getElementById('user').onkeydown = e => {
				if (e.key === 'Enter' && !e.target.value) {
					e.preventDefault()
					document.title = 'Missing name'
				}
			}
			</script></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	ctx := t.Context()
	p := do(t, s, Action{Op: "open", URL: "/"})
	if len(p.Controls) == 0 || len(p.Controls[0].Options) != 3 || !p.Controls[0].Options[1].Disabled {
		t.Fatalf("dropdown: %+v", p)
	}
	p, err := s.Select(ctx, p.Controls[0].Ref, "US")
	if err != nil || p.Title != "US changed" || !p.Controls[0].Options[2].Selected {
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			calls.Add(1)
			return
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, blocked.URL, 307)
			return
		}
		fmt.Fprintf(w, `<html><script src="%[1]s/x.js"></script>
		<script>fetch('%[1]s').catch(() => {});fetch('/post',{method:'POST'}).catch(() => {})</script>
		<a href="%[1]s">Off site</a>
		<form method=POST><button>Send</button></form>
		<form method=POST action="%[1]s"><button>Other</button></form></html>`, blocked.URL)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL})
	for _, raw := range []string{"file:///etc/passwd", "/redirect", blocked.URL, "http://user@" + strings.TrimPrefix(ts.URL, "http://")} {
		if _, err := s.Do(t.Context(), Action{Op: "open", URL: raw}); !errors.Is(err, ErrOrigin) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	page := do(t, s, Action{Op: "open", URL: "/"})
	if len(page.Controls) != 3 {
		t.Fatalf("%+v", page)
	}
	for i, want := range []error{ErrOrigin, ErrPost, ErrOrigin} {
		if _, err := s.Do(t.Context(), Action{Op: "click", Ref: page.Controls[i].Ref}); !errors.Is(err, want) {
			t.Fatalf("click %d: %v", i, err)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("blocked request reached server")
	}
}

func TestInterrupt(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/loop" {
			io.WriteString(w, `<html><script>while(true){}</script>`)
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
	mux.HandleFunc("/app/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "private", HttpOnly: true})
		io.WriteString(w, `<html><script>
			document.cookie = "sid=bad; Path=/app"
			document.cookie = "sid=deleted; Max-Age=0"
			document.cookie = "pref=blue; Max-Age=3600"
			document.cookie = "invalid=bad; HttpOnly"
			document.title = document.cookie
		</script></html>`)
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
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			t.Error("cancelled form reached the server")
		}
		io.WriteString(w, `<html><form method=post>
			<button>Submit</button>
			</form><script>
				document.querySelector('form').addEventListener('submit', event => {
					event.preventDefault()
					Promise.reject(new Error("private"))
				})
			</script></html>`)
	}))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, AllowPost: true})
	p := do(t, s, Action{Op: "open", URL: "/"})
	p = do(t, s, Action{Op: "click", Ref: p.Controls[0].Ref})
	if len(p.Warnings) == 0 || strings.Contains(strings.Join(p.Warnings, " "), "private") {
		t.Fatalf("missing or unredacted warning: %v", p.Warnings)
	}
}

// A local application that needs both a server cookie and a JS bearer token.
// The test uses the public browser API a host application would call.
func TestMessaging(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /start", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "cookie-secret", Path: "/", HttpOnly: true})
		io.WriteString(w, `<html><script>
			localStorage.setItem('auth', 'local-secret')
			sessionStorage.draft = 'tab-secret'
			location.assign('/inbox')
		</script></html>`)
	})
	mux.HandleFunc("GET /inbox", func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `<html><title>Inbox</title><p>When are you free?</p>
			<textarea aria-label="Reply"></textarea><button>Send</button>
			<script>
				const reply = document.querySelector('textarea')
				if (sessionStorage.getItem('draft')) document.title = 'Draft'
				if (!localStorage.auth) document.title = 'Signed out'
				document.querySelector('button').onclick = async () => {
					const res = await fetch('/messages', {
						method: 'POST',
						headers: {Authorization: 'Bearer ' + localStorage.getItem('auth'), 'Content-Type': 'application/json'},
						body: JSON.stringify({reply: reply.value})
					})
					document.title = res.ok ? 'Sent' : 'Failed'
				}
			</script></html>`)
	})
	var sends atomic.Int32
	mux.HandleFunc("POST /messages", func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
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
	reply, err := page.Find("textarea", "Reply")
	if err != nil {
		t.Fatal(err)
	}
	page, err = s.Fill(ctx, reply, "Tomorrow")
	if err != nil || strings.Contains(page.Text, "Tomorrow") {
		t.Fatal("fill failed or draft exposed")
	}
	send, err := page.Find("button", "Send")
	if err != nil {
		t.Fatal(err)
	}
	page, err = s.Click(ctx, send)
	if err != nil || page.Title != "Sent" || sends.Load() != 1 {
		t.Fatalf("reply: %+v %v", page, err)
	}
}
