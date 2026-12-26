package core

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func uploadSession(t *testing.T, cfg Config) (*Session, int) {
	t.Helper()
	cfg.Origin = "https://app.example"
	s, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	s.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "session", Value: "private", HttpOnly: true})
		http.ServeFile(w, r, "../test-data/browser/upload.html")
	})
	p, err := s.Open(t.Context(), "/")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := p.Find("file", "Attachments")
	if err != nil {
		t.Fatal(err)
	}
	return s, ref
}

func TestUploadSourcesAndSubmission(t *testing.T) {
	dir := t.TempDir()
	local := filepath.Join(dir, "original.bin")
	data := bytes.Repeat([]byte{0, 0xff}, maxBody/2+1)
	if err := os.WriteFile(local, data, 0600); err != nil {
		t.Fatal(err)
	}
	s, ref := uploadSession(t, Config{AllowPost: true, Uploads: UploadConfig{
		Directories: []string{dir}, AllowExternal: true, MaxSize: int64(len(data) + 5),
	}})
	s.uploads.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("download leaked headers: %v", r.Header)
		}
		switch r.URL.Path {
		case "/link":
			http.SetCookie(w, &http.Cookie{Name: "other", Value: "secret"})
			http.Redirect(w, r, "/blob", 302)
		case "/blob":
			w.Header().Set("Content-Disposition", `attachment; filename="readme.txt"`)
			io.WriteString(w, "hello")
		default:
			t.Fatalf("unexpected download %s", r.URL)
		}
	})
	ctx := t.Context()
	p, err := s.Upload(ctx, ref, UploadFile{Path: local, Filename: "renamed.bin"}, UploadFile{URL: "https://app.example/link?key=private"})
	if err != nil || !strings.Contains(p.Text, `input change C:\fakepath\renamed.bin renamed.bin,readme.txt hello`) ||
		strings.Contains(p.Text, dir) || strings.Contains(p.Text, "original.bin") {
		t.Fatalf("selection: %+v %v", p, err)
	}
	s.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Fatal(err)
		}
		files := r.MultipartForm.File["attachment"]
		if len(files) != 2 || files[0].Filename != "renamed.bin" || files[1].Filename != "readme.txt" || files[1].Header.Get("Content-Type") != "text/plain" {
			t.Fatalf("multipart files: %v", files)
		}
		for i, want := range [][]byte{data, []byte("hello")} {
			file, err := files[i].Open()
			if err != nil {
				t.Fatal(err)
			}
			got, err := io.ReadAll(file)
			file.Close()
			if err != nil || !bytes.Equal(got, want) {
				t.Errorf("%s attachment %d changed", r.URL.Path, i)
			}
		}
		io.WriteString(w, "received "+r.URL.Path)
	})
	for _, tc := range []struct{ target, path string }{{"#send", "/fetch"}, {"form button", "/native"}} {
		p, err := s.ClickSelector(ctx, tc.target)
		if err != nil || !strings.Contains(p.Text, "received "+tc.path) {
			t.Fatalf("%s: %+v %v", tc.target, p, err)
		}
	}
}

func TestUploadPolicyAndAtomicSelection(t *testing.T) {
	dir := t.TempDir()
	inside := filepath.Join(dir, "ok.txt")
	outside := filepath.Join(t.TempDir(), "other.txt")
	for name, content := range map[string]string{inside: "abcd", outside: "x"} {
		if err := os.WriteFile(name, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	locked, ref := uploadSession(t, Config{AllowExternal: true})
	for _, src := range []UploadFile{{Path: inside}, {URL: "https://app.example/file"}} {
		if _, err := locked.Upload(ctx, ref, src); err == nil {
			t.Fatalf("accepted source without upload permission: %v", src)
		}
	}
	s, ref := uploadSession(t, Config{Uploads: UploadConfig{Directories: []string{dir}, AllowExternal: true, MaxSize: 7}})
	s.uploads.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/private":
			http.Redirect(w, r, "https://127.0.0.1/blocked", 302)
		case "/large":
			io.WriteString(w, "abcd")
		default:
			t.Fatalf("unexpected request %s", r.URL)
		}
	})
	ok := UploadFile{Path: inside}
	if _, err := s.Upload(ctx, ref, ok); err != nil {
		t.Fatal(err)
	}
	if _, err := s.UploadSelector(ctx, "#single", ok, ok); err == nil {
		t.Fatal("accepted multiple files on single input")
	}
	if _, err := s.UploadSelector(ctx, "#send", ok); !errors.Is(err, ErrTarget) {
		t.Fatalf("button target: %v", err)
	}
	failures := []UploadFile{
		{Path: outside}, {Path: dir}, {Path: inside, Filename: "../escape"},
		{Path: inside, URL: "https://app.example/both"}, {URL: "http://app.example/insecure"},
		{URL: "https://app.example/private"},
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(outside, link); err == nil {
		failures = append(failures, UploadFile{Path: link})
	}
	for _, bad := range failures {
		if _, err := s.Upload(ctx, ref, bad); err == nil {
			t.Errorf("accepted invalid selection with %v", bad)
		}
	}
	for _, extra := range []UploadFile{ok, {URL: "https://app.example/large"}} {
		if _, err := s.Upload(ctx, ref, ok, extra); !errors.Is(err, errUploadSize) {
			t.Errorf("combined size: %v", err)
		}
	}
	p, err := s.ClickSelector(ctx, "#inspect")
	if err != nil || p.Title != "ok.txt" || !strings.Contains(p.Text, `C:\fakepath\ok.txt ok.txt`) {
		t.Fatalf("selection changed: %+v %v", p, err)
	}
	p, err = s.Upload(ctx, ref)
	if err != nil || !strings.Contains(p.Text, "input cleared") {
		t.Fatalf("clear: %+v %v", p, err)
	}
}
