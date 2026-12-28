package core

import (
	"mime"
	"net/http"
	"slices"
	"strings"
)

// corsTransport is only used for approved, cross-origin fetch and XHR.
// It has no cookie jar. An explicit credentials mode still requires consent
// from the server and rules out wildcard response headers.
type corsTransport struct {
	base        http.RoundTripper
	credentials bool
}

func (c corsTransport) permits(h http.Header, origin string) bool {
	allowed := h.Values("Access-Control-Allow-Origin")
	if len(allowed) != 1 {
		return false
	}
	if c.credentials {
		return allowed[0] == origin && slices.Equal(h.Values("Access-Control-Allow-Credentials"), []string{"true"})
	}
	return allowed[0] == "*" || allowed[0] == origin
}

func (c corsTransport) listed(h http.Header, key, field string) bool {
	for _, value := range h.Values("Access-Control-" + key) {
		for name := range strings.SplitSeq(value, ",") {
			name = strings.TrimSpace(name)
			if strings.EqualFold(name, field) || name == "*" && !c.credentials {
				return true
			}
		}
	}
	return false
}

func preflightHeaders(h http.Header) []string {
	var fields []string
	for name := range h {
		switch name {
		case "User-Agent", "Origin", "Accept-Language":
			continue
		case "Accept", "Content-Type":
			v := h.Get(name)
			if len(v) <= 128 && !strings.ContainsAny(v, "\"():<>?@[\\]{}\x7f") {
				kind, _, _ := mime.ParseMediaType(v)
				if name == "Accept" || kind == "application/x-www-form-urlencoded" || kind == "multipart/form-data" || kind == "text/plain" {
					continue
				}
			}
		}
		fields = append(fields, strings.ToLower(name))
	}
	slices.Sort(fields)
	return fields
}

func (c corsTransport) preflight(req *http.Request, fields []string) error {
	check, err := http.NewRequestWithContext(req.Context(), "OPTIONS", req.URL.String(), nil)
	if err != nil {
		return err
	}
	origin := req.Header.Get("Origin")
	check.Header.Set("Origin", origin)
	check.Header.Set("User-Agent", req.UserAgent())
	check.Header.Set("Access-Control-Request-Method", req.Method)
	check.Header.Set("Access-Control-Request-Headers", strings.Join(fields, ","))
	resp, err := c.base.RoundTrip(check)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || !c.permits(resp.Header, origin) {
		return ErrOrigin
	}
	for _, field := range fields {
		if !c.listed(resp.Header, "Allow-Headers", field) {
			return ErrOrigin
		}
	}
	return nil
}

func (c corsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if fields := preflightHeaders(req.Header); len(fields) > 0 {
		if err := c.preflight(req, fields); err != nil {
			if req.Body != nil {
				req.Body.Close()
			}
			return nil, err
		}
	}
	resp, err := c.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 || !c.permits(resp.Header, req.Header.Get("Origin")) {
		resp.Body.Close()
		return nil, ErrOrigin
	}
	visible := make(http.Header)
	for name, values := range resp.Header {
		switch name {
		case "Set-Cookie", "Set-Cookie2":
			continue
		case "Cache-Control", "Content-Language", "Content-Length", "Content-Type", "Expires", "Last-Modified", "Pragma":
		default:
			if !c.listed(resp.Header, "Expose-Headers", name) {
				continue
			}
		}
		visible[name] = values
	}
	resp.Header = visible
	return resp, nil
}
