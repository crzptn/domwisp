package core

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
)

type request struct {
	browse                    bool // explicit navigation by the caller
	replace                   bool // location.replace
	target                    *url.URL
	method, body, contentType string
	authorization, csrf       string
}

func get(u *url.URL) *request { return &request{target: u, method: "GET"} }

type response struct {
	url             *url.URL
	method          string
	status          int
	mediaType, body string
}

func (t *turn) load(r *request) (*response, error) {
	s := t.session
	client, err := t.clientFor(r.target, r.browse)
	if err != nil {
		return nil, err
	}
	switch r.method {
	case "GET":
		if r.body != "" {
			return nil, errors.New("GET body unsupported")
		}
	case "POST":
		if !s.allowPost || !sameOrigin(s.origin, r.target) {
			return nil, ErrPost
		}
	default:
		return nil, errors.New("unsupported request method")
	}
	t.requests++
	if t.requests > maxRequests || len(r.body) > maxBody || len(r.target.String()) > 16384 {
		return nil, errors.New("request limit exceeded")
	}
	req, err := http.NewRequestWithContext(t.ctx, r.method, r.target.String(), strings.NewReader(r.body))
	if err != nil {
		return nil, errors.New("invalid request")
	}
	req.Header.Set("User-Agent", s.browser.UserAgent)
	req.Header.Set("Accept-Language", s.acceptLanguage)
	if r.authorization != "" {
		req.Header.Set("Authorization", r.authorization)
	}
	if r.csrf != "" {
		req.Header.Set("X-CSRF-Token", r.csrf)
	}
	if r.method == "POST" {
		req.Header.Set("Origin", s.origin.Scheme+"://"+s.origin.Host)
		req.Header.Set("Content-Type", r.contentType)
	}
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, ErrOrigin) {
			return nil, ErrOrigin
		}
		if t.ctx.Err() != nil {
			return nil, t.ctx.Err()
		}
		// net/http errors can contain URLs with sensitive query parameters.
		return nil, errors.New("HTTP request failed")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 301, 302, 303, 307, 308:
		if res.Header.Get("Location") != "" {
			u, err := res.Location()
			if err != nil || !r.browse || r.method != "GET" || s.external == nil || sameOrigin(u, s.origin) {
				return nil, ErrOrigin
			}
			// Start a fresh request. Never replay a POST or forward auth headers.
			return t.load(&request{target: u, method: "GET", browse: true})
		}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, errors.New("reading response failed")
	}
	if len(data) > maxBody {
		return nil, errors.New("response exceeds 2 MiB")
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	return &response{
		url: res.Request.URL, method: res.Request.Method,
		status: res.StatusCode, mediaType: kind, body: string(data),
	}, nil
}
