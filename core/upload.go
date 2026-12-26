package core

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"golang.org/x/net/html"
)

// UploadFile names exactly one local path or public HTTPS URL. Filename
// overrides the basename exposed to the page.
type UploadFile struct {
	Path     string `json:"path,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
}

// Upload replaces the selection on a file input and fires input and change.
// Page scripts can read the files immediately. Pass no files to clear it.
func (s *Session) Upload(ctx context.Context, ref int, files ...UploadFile) (Snapshot, error) {
	if files == nil {
		files = []UploadFile{}
	}
	return s.Do(ctx, Action{Op: "upload", Ref: ref, Files: files})
}

// UploadSelector selects files on the single matching file input.
func (s *Session) UploadSelector(ctx context.Context, selector string, files ...UploadFile) (Snapshot, error) {
	if files == nil {
		files = []UploadFile{}
	}
	return s.Do(ctx, Action{Op: "upload", Selector: selector, Files: files})
}

type uploadPolicy struct {
	roots   []*os.Root
	client  *http.Client
	maxSize int64
}

func uploadPath(name string) (string, error) {
	if name == "" {
		return "", errors.New("empty upload path")
	}
	if name == "~" || strings.HasPrefix(filepath.ToSlash(name), "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		name = filepath.Join(home, name[1:])
	}
	return filepath.Abs(name)
}

func (u *uploadPolicy) init(cfg UploadConfig, transport *http.Transport) error {
	u.maxSize = cfg.MaxSize
	for _, dir := range cfg.Directories {
		name, err := uploadPath(dir)
		if err != nil {
			return err
		}
		root, err := os.OpenRoot(name)
		if err != nil {
			return fmt.Errorf("opening upload directory: %w", err)
		}
		u.roots = append(u.roots, root)
	}
	if cfg.AllowExternal {
		u.client = &http.Client{
			Transport:     externalTransport(transport),
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
	}
	return nil
}

func (u *uploadPolicy) close() {
	for _, root := range u.roots {
		root.Close()
	}
	u.roots = nil
	if u.client != nil {
		u.client.CloseIdleConnections()
	}
}

var errUploadSize = errors.New("combined file size exceeds uploads.maxSize")

func readUpload(r io.Reader, remaining int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, remaining+1))
	if err != nil {
		return nil, errors.New("cannot read upload file")
	}
	if int64(len(data)) > remaining {
		return nil, errUploadSize
	}
	return data, nil
}

func (u *uploadPolicy) localFile(name string, remaining int64) ([]byte, error) {
	abs, err := uploadPath(name)
	if err != nil {
		return nil, errors.New("invalid upload path")
	}
	for _, root := range u.roots {
		rel, err := filepath.Rel(root.Name(), abs)
		if err != nil || !filepath.IsLocal(rel) {
			continue
		}
		info, err := root.Stat(rel)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		file, err := root.Open(rel)
		if err != nil {
			continue
		}
		defer file.Close()
		info, err = file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			return nil, errors.New("expected a regular upload file")
		}
		if info.Size() > remaining {
			return nil, errUploadSize
		}
		return readUpload(file, remaining)
	}
	return nil, errors.New("file unavailable or outside allowed upload directories")
}

func validFilename(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, "/\\:") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func validUploadURL(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" ||
		(u.Port() != "" && u.Port() != "443") || len(u.String()) > 16384 {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	return net.ParseIP(host) == nil || publicAddress(net.JoinHostPort(host, "443"))
}

func (p *page) selectFiles(n *html.Node, a Action) error {
	if n.Data != "input" || inputType(n) != "file" {
		return ErrTarget
	}
	if !sameOrigin(p.s.origin, p.url) {
		return ErrOrigin
	}
	files := a.Files
	if files == nil {
		files = []UploadFile{{Path: a.Path, URL: a.URL, Filename: a.Filename}}
	} else if a.Path != "" || a.URL != "" || a.Filename != "" {
		return errors.New("use files or a single upload source")
	}
	if len(files) > 1 && !has(n, "multiple") {
		return errors.New("file input does not allow multiple files")
	}
	policy := &p.s.uploads
	for _, file := range files {
		if (file.Path == "") == (file.URL == "") {
			return errors.New("provide exactly one of path or url for each file")
		}
		if file.Filename != "" && !validFilename(file.Filename) {
			return errors.New("invalid upload filename")
		}
		if file.Path != "" && len(policy.roots) == 0 {
			return errors.New("local uploads require an allowed upload directory")
		}
		if file.URL != "" && policy.client == nil {
			return errors.New("remote uploads require uploads.allowExternal")
		}
	}
	remaining := policy.maxSize
	selection := make([]formField, 0, len(files))
	for _, file := range files {
		if err := p.turn.ctx.Err(); err != nil {
			return err
		}
		var data []byte
		var kind string
		var err error
		name := filepath.Base(file.Path)
		if file.Path != "" {
			data, err = policy.localFile(file.Path, remaining)
		} else {
			data, name, kind, err = p.turn.downloadFile(file.URL, remaining)
		}
		if err != nil {
			return err
		}
		if file.Filename != "" {
			name = file.Filename
		}
		if !validFilename(name) {
			return errors.New("invalid upload filename")
		}
		if kind == "" || kind == "application/octet-stream" {
			kind, _, _ = mime.ParseMediaType(mime.TypeByExtension(filepath.Ext(name)))
			if kind == "" {
				kind, _, _ = mime.ParseMediaType(http.DetectContentType(data))
			}
		}
		selection = append(selection, formField{File: true, Filename: name, Type: kind, Data: data})
		remaining -= int64(len(data))
	}
	if p.files == nil {
		p.files = make(map[*html.Node][]formField)
	}
	p.files[n] = selection
	return nil
}

// downloadFile uses a jar-free client and checks every redirect before dialing.
func (t *turn) downloadFile(raw string, remaining int64) ([]byte, string, string, error) {
	u, err := url.Parse(raw)
	for range 6 {
		if err != nil || !validUploadURL(u) {
			return nil, "", "", errors.New("upload URL must use public HTTPS on port 443")
		}
		t.requests++
		if t.requests > maxRequests {
			return nil, "", "", errors.New("request limit exceeded")
		}
		req, err := http.NewRequestWithContext(t.ctx, http.MethodGet, u.String(), nil)
		if err != nil {
			return nil, "", "", errors.New("invalid upload URL")
		}
		res, err := t.session.uploads.client.Do(req)
		if err != nil {
			return nil, "", "", errors.New("upload download blocked or failed")
		}
		switch res.StatusCode {
		case 301, 302, 303, 307, 308:
			res.Body.Close()
			next, locationErr := res.Location()
			if locationErr != nil {
				return nil, "", "", errors.New("invalid upload redirect")
			}
			u = next
			continue
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return nil, "", "", fmt.Errorf("upload download returned HTTP %d", res.StatusCode)
		}
		if res.ContentLength > remaining {
			return nil, "", "", errUploadSize
		}
		name := path.Base(u.Path)
		if _, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition")); err == nil && validFilename(params["filename"]) {
			name = params["filename"]
		}
		if !validFilename(name) {
			name = "download"
		}
		kind, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
		data, err := readUpload(res.Body, remaining)
		return data, name, kind, err
	}
	return nil, "", "", errors.New("too many upload redirects")
}
