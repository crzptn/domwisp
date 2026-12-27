package core

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type request struct {
	traverse                  bool
	delta                     int
	document                  bool
	script                    bool
	moduleReady               chan networkResult
	browse                    bool // explicit navigation by the caller
	replace                   bool // location.replace
	target                    *url.URL
	method, body, contentType string
	headers                   map[string]string
	timeout                   time.Duration
	multipart, binary         bool
}

func get(u *url.URL) *request { return &request{target: u, method: "GET"} }

type response struct {
	url             *url.URL
	method          string
	status          int
	mediaType, body string
	headers         http.Header
	statusText      string
	redirect        *url.URL
}

func (t *turn) load(r *request) (*response, error) {
	client, req, err := t.prepare(r)
	if err != nil {
		return nil, err
	}
	if r.document && t.page != nil {
		t.page.cancelRequests()
	}
	ctx := t.ctx
	if r.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, r.timeout)
		defer cancel()
	}
	resp, err := executeRequest(ctx, client, req)
	if err != nil || resp.redirect == nil {
		return resp, err
	}
	if !r.browse || r.method != "GET" || t.session.external == nil || sameOrigin(resp.redirect, t.session.origin) {
		return nil, ErrOrigin
	}
	// Never forward credentials or replay a POST across origins.
	return t.load(&request{target: resp.redirect, method: "GET", browse: true})
}

func (t *turn) prepare(r *request) (*http.Client, *http.Request, error) {
	s := t.session
	var client *http.Client
	if r.script && t.page != nil && !sameOrigin(r.target, t.page.url) {
		if !sameOrigin(t.page.url, s.origin) || !s.scripts.allows(r.target) {
			return nil, nil, ErrOrigin
		}
		client = s.scripts.client
	} else {
		var err error
		client, err = t.clientFor(r.target, r.browse)
		if err != nil {
			return nil, nil, err
		}
	}
	switch r.method {
	case "GET":
		if r.body != "" {
			return nil, nil, errors.New("GET body unsupported")
		}
	case "POST":
		if !s.allowPost || !sameOrigin(s.origin, r.target) {
			return nil, nil, ErrPost
		}
	default:
		return nil, nil, errors.New("unsupported request method")
	}
	t.requests++
	limit := int64(maxBody)
	if r.multipart {
		limit += s.uploads.maxSize
	} else if r.binary {
		limit = s.uploads.maxSize
	}
	if t.requests > maxRequests || int64(len(r.body)) > limit || len(r.target.String()) > 16384 {
		return nil, nil, errors.New("request limit exceeded")
	}
	req, err := http.NewRequest(r.method, r.target.String(), strings.NewReader(r.body))
	if err != nil {
		return nil, nil, errors.New("invalid request")
	}
	req.Header.Set("User-Agent", s.browser.UserAgent)
	req.Header.Set("Accept-Language", s.acceptLanguage)
	for key, value := range r.headers {
		switch key {
		case "accept", "authorization", "x-csrf-token", "x-requested-with":
			req.Header.Set(key, value)
		}
	}
	if r.method == "POST" {
		req.Header.Set("Origin", s.origin.Scheme+"://"+s.origin.Host)
		req.Header.Set("Content-Type", r.contentType)
	}
	return client, req, nil
}

func executeRequest(ctx context.Context, client *http.Client, req *http.Request) (*response, error) {
	res, err := client.Do(req.WithContext(ctx))
	if err != nil {
		if errors.Is(err, ErrOrigin) {
			return nil, ErrOrigin
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// net/http errors can contain URLs with sensitive query parameters.
		return nil, errors.New("HTTP request failed")
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 301, 302, 303, 307, 308:
		if res.Header.Get("Location") != "" {
			u, err := res.Location()
			if err != nil {
				return nil, ErrOrigin
			}
			return &response{redirect: u}, nil
		}
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("reading response failed")
	}
	if len(data) > maxBody {
		return nil, errors.New("response exceeds 2 MiB")
	}
	kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	return &response{
		url: res.Request.URL, method: res.Request.Method,
		headers: res.Header, statusText: http.StatusText(res.StatusCode),
		status: res.StatusCode, mediaType: kind, body: string(data),
	}, nil
}
