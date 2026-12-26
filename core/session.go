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

// Config is supplied by the trusted host, never by page scripts or agent actions.
type Config struct {
	Origin        string
	AllowExternal bool // allow explicit GET navigation to external HTTPS sites
	AllowPost     bool
	Profile       string // optional encrypted cookies and localStorage for one user and origin
	Key           []byte // 32 random bytes when Profile is set
}

// Action is one browser operation. Target an element by Ref or Selector.
// For query, Ref scopes the selector to descendants of that element.
type Action struct {
	Op        string `json:"op"`
	URL       string `json:"url,omitempty"`
	Ref       int    `json:"ref,omitempty"`
	Selector  string `json:"selector,omitempty"`
	Selectors bool   `json:"selectors,omitempty"` // Include generated selectors in this response.
	Offset    int    `json:"offset,omitempty"`    // Unicode code points for snapshot and html, elements for query.
	Limit     int    `json:"limit,omitempty"`     // Zero uses the operation's default.
	Value     string `json:"value,omitempty"`
	Key       string `json:"key,omitempty"`
	MS        int    `json:"ms,omitempty"`
	Timeout   int    `json:"timeout,omitempty"` // Virtual milliseconds for waitFor.
}

// Session owns a single tab. Call Do serially.
type Session struct {
	origin    *url.URL
	allowPost bool
	client    *http.Client
	external  http.RoundTripper
	visits    map[string]*profile
	profile   *profile
	page      *page
	history   history
	nextRef   int
	closed    bool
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
	primary, err := newProfile(u, cfg.Profile, cfg.Key)
	if err != nil {
		return nil, err
	}
	s := &Session{origin: u, profile: primary, allowPost: cfg.AllowPost}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.MaxResponseHeaderBytes = 128 << 10
	if localhost && u.Scheme == "http" {
		// Preserve the localhost origin and reject non-loopback DNS answers.
		transport.DialContext = (&net.Dialer{Control: checkLoopback}).DialContext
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
	return s, nil
}

// Close releases the tab, its profiles and idle connections.
func (s *Session) Close() {
	s.client.CloseIdleConnections()
	if s.external != nil {
		(&http.Client{Transport: s.external}).CloseIdleConnections()
		s.visits = nil
	}
	s.page = nil
	s.history = history{}
	s.profile = nil
	s.client.Jar = nil
	s.closed = true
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

// Wait advances the page's virtual timers by up to one minute.
func (s *Session) Wait(ctx context.Context, d time.Duration) (Snapshot, error) {
	if d < 0 || d > time.Minute {
		return Snapshot{}, errors.New("wait outside supported range")
	}
	return s.Do(ctx, Action{Op: "wait", MS: int(d.Milliseconds())})
}

// A turn shares a deadline and request budget across navigations, scripts and fetch.
type turn struct {
	ctx      context.Context
	session  *Session
	page     *page // document whose scripts and subrequests are running
	requests int
}

// Snapshot reads the current page without triggering navigation.
// To include generated CSS selectors, use [Session.Do] with
// Action{Op: "snapshot", Selectors: true}.
func (s *Session) Snapshot(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "snapshot"})
}

// Do returns the resulting page after one action. A failed action may have
// reached the server. Do not retry writes without first verifying their effect.
func (s *Session) Do(ctx context.Context, a Action) (Snapshot, error) {
	if s.closed {
		return Snapshot{}, errors.New("session closed")
	}
	switch a.Op {
	case "snapshot", "html", "query":
		if err := ctx.Err(); err != nil {
			return Snapshot{}, err
		}
		if s.page == nil {
			return Snapshot{}, errors.New("open a page first")
		}
		return s.page.snapshot(a)
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := &turn{ctx: ctx, session: s, page: s.page}
	err := t.run(a)
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	if saveErr := s.profile.save(); saveErr != nil {
		return Snapshot{}, errors.Join(err, fmt.Errorf("saving session after action: %w", saveErr))
	}
	if err != nil {
		return Snapshot{}, err
	}
	return s.page.snapshot(Action{Selectors: a.Selectors})
}

func (t *turn) run(a Action) error {
	s := t.session
	var next *request
	index := -1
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
		var err error
		index, err = s.history.target(a.Op)
		if err != nil {
			return err
		}
		next = get(s.history.urls[index])
		next.browse = true
	case "wait", "waitFor":
		return t.wait(a)
	case "click", "fill", "press", "select":
		if s.page == nil {
			return errors.New("open a page first")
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
		if next.replace {
			index = s.history.current
		}
		if clicked != nil && next.method == "GET" && *clicked == *next.target {
			next.browse = true
		}
	default:
		return errors.New("unknown action")
	}
	return t.navigate(next, index)
}

// Commit only the final document. A blocked redirect or failed load leaves
// the previous page and both directions of its history intact.
func (t *turn) navigate(next *request, index int) error {
	s := t.session
	for range maxNavigations {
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
		t.page = p
		if err := p.run(t, Action{Op: "open"}); err != nil {
			return err
		}
		if err := t.ctx.Err(); err != nil {
			return err
		}
		if p.next == nil {
			s.history.commit(index, resp)
			s.page = p
			return nil
		}
		next = p.next
	}
	return errors.New("too many navigations")
}
