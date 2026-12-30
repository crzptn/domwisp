// Package core implements browser sessions, navigation and page execution.
package core

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

const (
	maxBody        = 2 << 20
	maxRequests    = 24
	maxNavigations = 8
)

var (
	ErrOrigin = errors.New("URL outside the approved origin")
	ErrPost   = errors.New("POST requires host authorization")
	ErrTarget = errors.New("unknown, stale or unavailable control")
)

// Session owns a single tab and serializes actions and script callbacks.
type Session struct {
	origin         *url.URL
	browser        BrowserConfig
	acceptLanguage string
	screen         Screen
	viewport       Viewport
	snapshot       SnapshotConfig
	uploads        uploadPolicy
	allowPost      bool
	client         *http.Client
	scripts        scriptPolicy
	cache          scriptCache
	requestOrigins map[string]bool
	requests       http.RoundTripper
	external       http.RoundTripper
	visits         map[string]*profile
	profile        *profile
	page           *page
	nextRef        int
	loop           eventLoop
}

// New creates an isolated session. The caller owns the session and should close it.
func New(cfg Config) (*Session, error) {
	u, err := url.Parse(cfg.Origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		(u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, errors.New("provide a bare site origin, e.g. https://example.org")
	}
	localhost := strings.EqualFold(u.Hostname(), "localhost")
	if u.Scheme != "https" && !(u.Scheme == "http" && (localhost || net.ParseIP(u.Hostname()).IsLoopback())) {
		return nil, errors.New("HTTPS required except on localhost or loopback IPs")
	}
	u.Path = "/"
	u.Host = strings.ToLower(u.Host)
	if err := cfg.resolve(); err != nil {
		return nil, err
	}
	primary, err := newProfile(u, cfg.Profile, cfg.Key)
	if err != nil {
		return nil, err
	}
	primary.cookiesDisabled = !*cfg.Browser.CookiesEnabled
	s := &Session{
		origin: u, profile: primary, allowPost: cfg.AllowPost,
		browser: cfg.Browser, acceptLanguage: cfg.Browser.acceptLanguage(),
		screen: cfg.Screen, viewport: cfg.Viewport, snapshot: cfg.Snapshot,
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxResponseHeaderBytes = 128 << 10
	if localhost && u.Scheme == "http" {
		// Preserve the localhost origin and reject non-loopback DNS answers.
		transport.DialContext = (&net.Dialer{Control: checkLoopback}).DialContext
	}
	if err := s.scripts.init(cfg.JavaScript, transport); err != nil {
		return nil, err
	}
	if len(cfg.JavaScript.RequestOrigins) > 0 {
		s.requestOrigins, err = approvedHosts(cfg.JavaScript.RequestOrigins, "requestOrigins")
		if err != nil {
			return nil, err
		}
		s.requests = externalTransport(transport)
	}
	if cfg.AllowExternal {
		s.external = externalTransport(transport)
		s.visits = make(map[string]*profile)
	}
	s.client = &http.Client{
		Jar:       primary,
		Transport: transport,
		// Stop at origin boundaries so we can switch cookie jars and drop headers.
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 6 {
				return errors.New("too many redirects")
			}
			if req.URL.User != nil || req.URL.Opaque != "" {
				return ErrOrigin
			}
			if !sameOrigin(req.URL, via[0].URL) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
	if err := s.uploads.init(cfg.Uploads, transport); err != nil {
		s.release()
		return nil, err
	}
	s.startLoop(cfg.JavaScript)
	return s, nil
}

func (s *Session) release() {
	s.cache = scriptCache{}
	s.uploads.close()
	if s.scripts.client != nil {
		s.scripts.client.CloseIdleConnections()
	}
	s.client.CloseIdleConnections()
	if s.requests != nil {
		(&http.Client{Transport: s.requests}).CloseIdleConnections()
	}
	if s.external != nil {
		(&http.Client{Transport: s.external}).CloseIdleConnections()
		s.visits = nil
	}
	s.page = nil
	s.profile = nil
	s.client.Jar = nil
}

// Open navigates to an absolute or relative URL and executes page scripts.
func (s *Session) Open(ctx context.Context, url string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "open", URL: url})
}

// Fill updates an editable element and fires input and change events.
func (s *Session) Fill(ctx context.Context, ref int, value string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "fill", Ref: ref, Value: value})
}

// Click activates an element and follows any resulting navigation.
func (s *Session) Click(ctx context.Context, ref int) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "click", Ref: ref})
}

// Wait runs timers and request callbacks for up to one minute on the page clock.
func (s *Session) Wait(ctx context.Context, d time.Duration) (Snapshot, error) {
	if d < 0 || d > time.Minute {
		return Snapshot{}, errors.New("wait outside supported range")
	}
	return s.Do(ctx, Action{Op: "wait", MS: int(d.Milliseconds())})
}

// A turn shares a deadline and request budget across navigations, scripts and fetch.
type turn struct {
	ctx     context.Context
	session *Session
	page    *page // document whose scripts and subrequests are running
	*requestBudget
}

type requestBudget struct {
	requests int
	scripts  scriptBudget
}

// Snapshot reads the current page without triggering navigation.
// To include generated CSS selectors, use [Session.Do] with
// Action{Op: "snapshot", Selectors: true}.
func (s *Session) Snapshot(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "snapshot"})
}

// Do returns the page after one action. By default, navigation and interaction
// wait for fetch headers, whole-body reads, XHR and dynamic import callbacks.
// Streams continue between actions. Use [Session.WaitFor] to observe updates
// or [Action.Background] to return while requests are still in flight.
//
// A failed action may have reached the server. Check its effect before retrying a write.
func (s *Session) Do(ctx context.Context, a Action) (Snapshot, error) {
	cmd := command{ctx: ctx, action: a, reply: make(chan outcome)}
	select {
	case <-ctx.Done():
		return Snapshot{}, ctx.Err()
	case <-s.loop.ctx.Done():
		return Snapshot{}, errors.New("session closed")
	case s.loop.commands <- cmd:
	}
	result := <-cmd.reply
	return result.snapshot, result.err
}

func (s *Session) perform(ctx context.Context, a Action) (Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return Snapshot{}, err
	}
	if err := s.snapshot.apply(&a); err != nil {
		return Snapshot{}, err
	}
	switch a.Op {
	case "snapshot", "html", "query":
		if s.page == nil {
			return Snapshot{}, errors.New("open a page first")
		}
		return s.page.snapshot(a)
	}
	limit := 30 * time.Second
	switch a.Op {
	case "open", "back", "forward", "reload", "waitFor", "wait":
		// Timers can start another module graph even on a virtual clock.
		limit += time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	stop := context.AfterFunc(s.loop.ctx, cancel)
	defer stop()
	defer cancel()
	t := s.newTurn(ctx)
	err := t.run(a)
	if err == nil && !a.Background && a.Op != "waitFor" {
		err = t.settle()
	}
	if ctx.Err() != nil {
		err = ctx.Err()
		if t.page != nil {
			t.page.cancelRequests()
		}
	}
	if saveErr := s.profile.save(); saveErr != nil {
		return Snapshot{}, errors.Join(err, fmt.Errorf("saving session after action: %w", saveErr))
	}
	if err != nil {
		return Snapshot{}, err
	}
	a.Ref, a.Selector = 0, ""
	return s.page.snapshot(a)
}

func (t *turn) run(a Action) error {
	s := t.session
	var next *request
	switch a.Op {
	case "open":
		if a.URL == "" {
			return errors.New("missing URL")
		}
		base := s.origin
		if s.page != nil {
			base = s.page.url
		}
		u, err := base.Parse(a.URL)
		if err != nil {
			return errors.New("invalid URL")
		}
		next = get(u)
		next.browse = true
	case "back", "forward", "reload":
		delta := map[string]int{"back": -1, "forward": 1, "reload": 0}
		next = traverse(delta[a.Op])
		next.browse = true
	case "wait", "waitFor":
		return t.wait(a)
	case "click", "fill", "press", "select", "scroll", "upload":
		if s.page == nil {
			return errors.New("open a page first")
		}
		if a.Op == "scroll" {
			return t.scroll(a)
		}
		n, err := s.page.target(a)
		if err != nil {
			return err
		}
		a.Ref = s.page.id(n)
		// Authorize only the anchor destination visible before any event handlers ran.
		var clicked *url.URL
		if a.Op == "click" && n.Data == "a" && has(n, "href") {
			clicked, _ = s.page.url.Parse(attr(n, "href"))
		}
		if err := s.page.run(t, a); err != nil {
			return err
		}
		next = s.page.next
		if next == nil {
			return nil
		}
		if clicked != nil && next.method == "GET" && *clicked == *next.target {
			next.browse = true
		}
	default:
		return errors.New("unknown action")
	}
	return t.navigate(next)
}

func (t *turn) navigate(next *request) error {
	s := t.session
	defer func() {
		if t.page != nil && t.page != s.page {
			t.page.cancelRequests()
		}
	}()
	var base history
	if s.page != nil {
		base = s.page.history
	}
	index := -1
	for range maxNavigations {
		if next.replace && t.page == s.page && s.page != nil {
			index = base.current
		}
		traversing := next.traverse
		if traversing {
			p := t.page
			if p == nil {
				return ErrNoHistory
			}
			base = p.history
			i, err := base.target(next.delta)
			if err != nil {
				return err
			}
			entry := base.entries[i]
			if next.delta != 0 && entry.doc == base.active().doc {
				p.history.current, p.url = i, entry.url
				if err := p.run(t, Action{Op: "popstate"}); err != nil {
					return err
				}
				if p.next == nil {
					s.page = p
					return nil
				}
				base, index, next = p.history, -1, p.next
				continue
			}
			index = i
			next = &request{target: entry.url, method: "GET", browse: next.browse}
		}
		next.document = true
		resp, err := t.load(next)
		if err != nil {
			return err
		}
		body := resp.body
		switch resp.mediaType {
		case "text/html", "application/xhtml+xml":
		case "text/plain", "application/json", "":
			body = "<pre>" + html.EscapeString(body) + "</pre>"
		default:
			return errors.New("unsupported document type")
		}
		doc, err := html.Parse(strings.NewReader(body))
		if err != nil {
			return errors.New("invalid HTML")
		}
		p := newPage(s, doc, resp)
		p.history = base.loaded(index, resp, traversing)
		t.page = p
		if err := p.run(t, Action{Op: "open"}); err != nil {
			return err
		}
		if err := t.ctx.Err(); err != nil {
			return err
		}
		if p.next == nil {
			s.page = p
			return nil
		}
		next = p.next
	}
	return errors.New("too many navigations")
}
