package core

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
)

func sameOrigin(a, b *url.URL) bool {
	return a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}

func checkLoopback(_, address string, _ syscall.RawConn) error {
	endpoint, err := netip.ParseAddrPort(address)
	if err != nil || !endpoint.Addr().IsLoopback() {
		return ErrOrigin
	}
	return nil
}

func (t *turn) clientFor(u *url.URL, browse bool) (*http.Client, error) {
	s := t.session
	if u.User != nil || u.Opaque != "" || u.Hostname() == "" {
		return nil, ErrOrigin
	}
	// Scripts, fetch, forms and scripted navigation stay within the page's origin.
	if !browse && (t.page == nil || !sameOrigin(u, t.page.url)) {
		return nil, ErrOrigin
	}
	if sameOrigin(u, s.origin) {
		return s.client, nil
	}
	if s.external == nil || u.Scheme != "https" || (u.Port() != "" && u.Port() != "443") {
		return nil, ErrOrigin
	}
	key := strings.ToLower(u.Host)
	p := s.visits[key]
	if p == nil {
		if len(s.visits) >= 32 {
			return nil, errors.New("external origin limit reached")
		}
		p = &profile{Jar: emptyJar(), cookiesDisabled: s.profile.cookiesDisabled}
		s.visits[key] = p
	}
	return &http.Client{Transport: s.external, Jar: p, CheckRedirect: s.client.CheckRedirect}, nil
}

func (s *Session) pageProfile(u *url.URL) *profile {
	if sameOrigin(u, s.origin) {
		return s.profile
	}
	return s.visits[strings.ToLower(u.Host)]
}

// Check the resolved address on the actual connection, including after DNS changes.
func externalTransport(base *http.Transport) *http.Transport {
	tr := base.Clone()
	dialer := net.Dialer{Control: func(_, address string, _ syscall.RawConn) error {
		if !publicAddress(address) {
			return ErrOrigin
		}
		return nil
	}}
	tr.DialContext = dialer.DialContext
	return tr
}

var specialRanges = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
}

func publicAddress(address string) bool {
	endpoint, err := netip.ParseAddrPort(address)
	if err != nil || endpoint.Port() != 443 {
		return false
	}
	ip := endpoint.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range specialRanges {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}
