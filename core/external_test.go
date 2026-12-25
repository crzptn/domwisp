package core

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

type testTransport http.HandlerFunc

func (serve testTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	serve(w, req)
	resp := w.Result()
	resp.Request = req
	return resp, nil
}

func TestExternalBrowsing(t *testing.T) {
	s, err := New(Config{Origin: "https://app.example", AllowExternal: true, AllowPost: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	ctx := t.Context()
	s.client.Transport = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			t.Errorf("unexpected request to original site %s", r.URL)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "primary", Path: "/"})
		io.WriteString(w, `<html><script>localStorage.token='primary';sessionStorage.tab='primary'</script>
			<a href="https://docs.app.example">Docs</a>
			<a href="https://docs.app.example" onclick="this.href='https://unexpected.example'">Modified</a>
			<form action="https://docs.app.example" method="post"><button>Submit</button></form>`)
	})
	visits := 0
	s.external = testTransport(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" || r.Header.Get("Authorization") != "" || r.Method != "GET" {
			t.Errorf("unexpected request %v", r)
		}
		switch r.URL.Host {
		case "docs.app.example":
			if r.Header.Get("Cookie") != "" {
				t.Error("primary cookie forwarded")
			}
			http.SetCookie(w, &http.Cookie{Name: "visitor", Value: "first", Domain: "app.example"})
			http.Redirect(w, r, "https://www.app.example/help", 301)
		case "www.app.example":
			visits++
			if visits == 1 && r.Header.Get("Cookie") != "" {
				t.Error("cookie crossed redirect")
			}
			if visits == 2 && r.Header.Get("Cookie") != "visitor=second" {
				t.Error("lost external cookie")
			}
			io.WriteString(w, `<html><script>
			document.title = [localStorage.token,sessionStorage.tab,document.cookie].join('|')
			document.cookie='visitor=second; Path=/'
			localStorage.token='external'
			sessionStorage.tab='external'
			fetch('https://app.example/sensitive').catch(()=>{})
			</script><form method=post><button>External post</button></form>`)
		default:
			t.Errorf("unexpected request to %s", r.URL)
		}
	})
	page, err := s.Open(ctx, "/")
	if err != nil || len(page.Controls) != 3 {
		t.Fatalf("%+v %v", page, err)
	}
	if _, err := s.ClickSelector(ctx, "a[onclick]"); !errors.Is(err, ErrOrigin) {
		t.Fatalf("modified destination allowed: %v", err)
	}
	if _, err := s.Click(ctx, page.Controls[2].Ref); !errors.Is(err, ErrOrigin) {
		t.Fatalf("cross-origin form allowed: %v", err)
	}
	if _, err := s.ClickSelector(ctx, "a"); !errors.Is(err, ErrAmbiguous) {
		t.Fatalf("ambiguous link: %v", err)
	}
	page, err = s.ClickSelector(ctx, "a:first-of-type")
	if err != nil || page.URL != "https://www.app.example/help" || page.Title != "||" || len(page.Warnings) != 1 {
		t.Fatalf("external page: %+v %v", page, err)
	}
	if _, err := s.Click(ctx, page.Controls[0].Ref); !errors.Is(err, ErrPost) {
		t.Fatalf("external POST: %v", err)
	}
	if p, err := s.Back(ctx); err != nil || p.URL != "https://app.example/" {
		t.Fatalf("back to primary origin: %+v %v", p, err)
	}
	if p, err := s.Forward(ctx); err != nil || p.Title != "external|external|visitor=second" {
		t.Fatalf("forward to external origin: %+v %v", p, err)
	}
	page, err = s.Open(ctx, "/help")
	if err != nil || page.Title != "external|external|visitor=second" {
		t.Fatalf("external state: %+v %v", page, err)
	}
	if s.profile.local.items["token"] != "primary" || s.profile.tab.items["tab"] != "primary" || s.profile.documentCookie(s.origin) != "sid=primary" {
		t.Fatal("primary state changed")
	}
	for _, raw := range []string{"http://other.example", "https://other.example:123", "https://user@other.example", "file:///home/"} {
		if _, err := s.Open(ctx, raw); !errors.Is(err, ErrOrigin) {
			t.Fatalf("unexpected result for %s: %v", raw, err)
		}
	}
}

func TestExternalAddressFilter(t *testing.T) {
	for _, address := range []string{"127.0.0.1:443", "[::1]:443", "[::ffff:10.0.0.1]:443", "192.168.0.1:443", "169.254.169.254:443", "100.64.0.1:443", "8.8.8.8:80", "[fd00::1]:443"} {
		if publicAddress(address) {
			t.Errorf("unexpectedly allowed %s", address)
		}
	}
	if !publicAddress("8.8.8.8:443") || !publicAddress("[2606:4700:4700::1111]:443") {
		t.Fatal("public address rejected")
	}
}

func TestLocalhostOrigin(t *testing.T) {
	s, err := New(Config{Origin: "http://localhost:9090"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := New(Config{Origin: "http://localhost.example:9090"}); err == nil {
		t.Fatal("non-loopback HTTP origin accepted")
	}
	for _, address := range []string{"127.0.0.1:9090", "[::1]:9090"} {
		if err := checkLoopback("tcp", address, nil); err != nil {
			t.Fatal(address, err)
		}
	}
	if !errors.Is(checkLoopback("tcp", "192.168.1.2:9090", nil), ErrOrigin) {
		t.Fatal("non-loopback address accepted")
	}
}
