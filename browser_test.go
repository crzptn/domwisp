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
	if len(p.Controls) != 1 || p.Controls[0] != next {
		t.Fatalf("after timer: %+v", p)
	}
	if do(t, s, Action{Op: "click", Ref: next.Ref}).URL != ts.URL+"/next" {
		t.Fatal("could not follow the inserted link")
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
