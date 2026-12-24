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

// Action is a single browser operation, also used by the JSON Lines worker.
type Action struct {
	Op    string `json:"op"`
	URL   string `json:"url,omitempty"`
	Ref   int    `json:"ref,omitempty"`
	Value string `json:"value,omitempty"`
	MS    int    `json:"ms,omitempty"`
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
	s.profile = nil
	s.client.Jar = nil
	s.closed = true
}

// Open navigates to an absolute or relative URL and executes page scripts.
func (s *Session) Open(ctx context.Context, url string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "open", URL: url})
}

// Fill updates an editable control from the latest snapshot, firing input and change.
func (s *Session) Fill(ctx context.Context, ref int, value string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "fill", Ref: ref, Value: value})
}

// Click activates a control and follows any resulting navigation.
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
	requests int
}

// Snapshot reads the current page without triggering navigation.
func (s *Session) Snapshot(ctx context.Context) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "snapshot"})
}

// Do returns the resulting page after one action. A failed action may have
// reached the server. Do not retry writes without first verifying their effect.
func (s *Session) Do(ctx context.Context, a Action) (Snapshot, error) {
	if s.closed {
		return Snapshot{}, errors.New("session closed")
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	t := &turn{ctx: ctx, session: s}
	err := t.run(a)
	if ctx.Err() != nil {
		s.page = nil
		err = ctx.Err()
	}
	if saveErr := s.profile.save(); saveErr != nil {
		return Snapshot{}, errors.Join(err, fmt.Errorf("saving session after action: %w", saveErr))
	}
	if err != nil {
		return Snapshot{}, err
	}
	return s.page.snapshot(), nil
}

func (t *turn) run(a Action) error {
	s := t.session
	var next *request
	if a.Op == "open" {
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
	} else {
		if s.page == nil {
			return errors.New("open a page first")
		}
		if a.Op == "snapshot" {
			return nil
		}
		// Authorize only the anchor destination visible before any event handlers ran.
		var clicked *url.URL
		if n := s.page.controls[a.Ref]; a.Op == "click" && n != nil && n.Data == "a" && has(n, "href") {
			clicked, _ = s.page.url.Parse(attr(n, "href"))
		}
		if err := s.page.run(t, a); err != nil {
			return err
		}
		next = s.page.next
		if clicked != nil && next != nil && next.method == "GET" && *clicked == *next.target {
			next.browse = true
		}
	}
	for i := 0; next != nil; i++ {
		if i >= maxNavigations {
			return errors.New("too many navigations")
		}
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
		s.page = p
		if err := p.run(t, Action{Op: "open"}); err != nil {
			return err
		}
		next = p.next
	}
	return nil
}
