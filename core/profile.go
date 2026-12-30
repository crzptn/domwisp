package core

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

// The standard jar handles request matching. Its Cookies method omits scope
// and expiry, so capture Set-Cookie records (including redirects) for resume.
type profile struct {
	*cookiejar.Jar
	mu                    sync.Mutex // HTTP responses can update cookies while scripts access storage.
	cookiesDisabled       bool
	local, tab, databases storage
	path                  string
	aead                  cipher.AEAD
	scope                 []byte
	records               []*http.Cookie
	dirty                 bool
}

// Session storage belongs to a live tab and never goes to disk.
type diskProfile struct {
	Databases map[string]string `json:"indexedDB,omitempty"`
	Cookies   []*http.Cookie    `json:"cookies"`
	Local     map[string]string `json:"localStorage"`
}

func emptyJar() *cookiejar.Jar {
	j, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	return j
}

func newProfile(origin *url.URL, path string, key []byte) (*profile, error) {
	// This v1 format identifier authenticates existing profiles across the rename.
	p := &profile{Jar: emptyJar(), path: path, scope: []byte("agent-web/v1 " + origin.String())}
	if path == "" {
		return p, nil
	}
	if len(key) != 32 {
		return nil, errors.New("encrypted profiles require a 32-byte key")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	p.aead, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	raw, err := p.aead.Open(nil, nil, data, p.scope)
	if err != nil {
		return nil, errors.New("cannot authenticate profile for this origin and key")
	}
	var disk diskProfile
	if err := json.Unmarshal(raw, &disk); err != nil {
		return nil, err
	}
	p.records = disk.Cookies
	for key, value := range disk.Databases {
		if !p.databases.set(key, value) {
			return nil, errors.New("profile exceeds IndexedDB quota")
		}
	}
	for key, value := range disk.Local {
		if !p.local.set(key, value) {
			return nil, errors.New("profile exceeds localStorage quota")
		}
	}
	p.prune()
	p.Jar.SetCookies(origin, p.records)
	return p, nil
}

func (p *profile) prune() {
	now := time.Now()
	n := len(p.records)
	p.records = slices.DeleteFunc(p.records, func(c *http.Cookie) bool {
		return !c.Expires.IsZero() && !c.Expires.After(now)
	})
	if len(p.records) != n {
		p.dirty = true
	}
}

func (p *profile) Cookies(u *url.URL) []*http.Cookie {
	if p.cookiesDisabled {
		return nil
	}
	return p.Jar.Cookies(u)
}

func (p *profile) SetCookies(u *url.URL, cookies []*http.Cookie) {
	p.store(u, cookies, false)
}

func (p *profile) setDocumentCookie(u *url.URL, raw string) {
	c, err := http.ParseSetCookie(raw)
	if err == nil && !c.HttpOnly {
		p.store(u, []*http.Cookie{c}, true)
	}
}

func (p *profile) documentCookie(u *url.URL) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cookiesDisabled {
		return ""
	}
	// Filter before matching. Two cookies can share a name and value
	// yet have different paths and HttpOnly flags.
	visible := emptyJar()
	for _, c := range p.records {
		if !c.HttpOnly {
			visible.SetCookies(u, []*http.Cookie{c})
		}
	}
	req := http.Request{Header: make(http.Header)}
	for _, c := range visible.Cookies(u) {
		req.AddCookie(c)
	}
	return req.Header.Get("Cookie")
}

func (p *profile) store(u *url.URL, cookies []*http.Cookie, fromScript bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cookiesDisabled {
		return
	}
	p.prune()
	for _, cookie := range cookies {
		c := *cookie
		if c.Partitioned || (strings.HasPrefix(c.Name, "__Secure-") && !c.Secure) ||
			(strings.HasPrefix(c.Name, "__Host-") && (!c.Secure || c.Domain != "" || c.Path != "/")) {
			continue
		}
		if !strings.HasPrefix(c.Path, "/") {
			c.Path = "/"
			if i := strings.LastIndex(u.Path, "/"); i > 0 {
				c.Path = u.Path[:i]
			}
		}
		// Validate domain scope even for deletions before replacing a record.
		if c.Domain != "" {
			probe := emptyJar()
			probe.SetCookies(u, []*http.Cookie{{Name: c.Name, Domain: c.Domain, Path: "/"}})
			if len(probe.Cookies(u)) == 0 {
				continue
			}
		}
		if c.MaxAge > 0 {
			c.Expires = time.Now().Add(time.Duration(min(c.MaxAge, 400*86400)) * time.Second)
			c.MaxAge = 0
		}
		c.Raw, c.RawExpires, c.Unparsed = "", "", nil
		domain := func(c *http.Cookie) string {
			if c.Domain == "" {
				return strings.ToLower(u.Hostname())
			}
			return strings.ToLower(strings.TrimPrefix(c.Domain, "."))
		}
		index := slices.IndexFunc(p.records, func(old *http.Cookie) bool {
			return old.Name == c.Name && old.Path == c.Path && domain(old) == domain(&c)
		})
		if fromScript && index >= 0 && p.records[index].HttpOnly {
			continue
		}
		remove := c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(time.Now()))
		switch {
		case remove && index < 0:
			continue
		case remove:
			p.records = slices.Delete(p.records, index, index+1)
		case index >= 0:
			p.records[index] = &c
		case len(p.records) < 180:
			p.records = append(p.records, &c)
		default:
			continue
		}
		p.Jar.SetCookies(u, []*http.Cookie{&c})
		p.dirty = true
	}
}

func (p *profile) save() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.path == "" {
		return nil
	}
	p.prune()
	if !p.dirty {
		return nil
	}
	raw, err := json.Marshal(diskProfile{Cookies: p.records, Local: p.local.items, Databases: p.databases.items})
	if err != nil {
		return err
	}
	data := p.aead.Seal(nil, nil, raw, p.scope)
	f, err := os.CreateTemp(filepath.Dir(p.path), ".domwisp-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(f.Name(), p.path); err != nil {
		return err
	}
	p.dirty = false
	return nil
}
