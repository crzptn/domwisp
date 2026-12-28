package domwisp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func configFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConfigRejectsInvalidPreferences(t *testing.T) {
	for _, input := range []string{
		`{"navigation":{"allowPosts":true}}`,
		`{"browser":{"userAgent":"ok\r\nX-Extra: bad"}}`,
		`{"snapshot":{"limit":16001}}`,
		`{"screen":{"width":-1}}`,
		`{} {}`,
	} {
		cfg, err := LoadConfig(configFile(t, input))
		if err == nil {
			cfg.Origin = "https://example.org"
			if s, err := New(cfg); err == nil {
				s.Close()
				t.Errorf("accepted invalid configuration %s", input)
			}
		}
	}
}

func TestSnapshotOverrides(t *testing.T) {
	ts := httptest.NewServer(fixture(t, "selectors.html"))
	defer ts.Close()
	s := start(t, Config{Origin: ts.URL, Snapshot: SnapshotConfig{
		Selectors: true, Limit: 3, ControlsLimit: 1, LandmarksLimit: 1,
	}})
	do(t, s, Action{Op: "open", URL: "/"})
	command := func(input string) Snapshot {
		t.Helper()
		var a Action
		if err := json.Unmarshal([]byte(input), &a); err != nil {
			t.Fatal(err)
		}
		return do(t, s, a)
	}
	page := command(`{"op":"snapshot","offset":6,"limit":6,"controlsLimit":2,"landmarksLimit":2,"selectors":false}`)
	if page.Text != "Second" || len(page.Controls) != 2 || len(page.Landmarks) != 2 || page.Controls[0].Selector != "" || page.Landmarks[0].Selector != "" {
		t.Fatalf("overrides lost: %+v", page)
	}
	if p := command(`{"op":"html","limit":0}`); p.HasMore {
		t.Fatalf("explicit zero inherited the text limit: %+v", p)
	}
	if p := command(`{"op":"query","selector":"input"}`); p.Limit != 50 || len(p.Matches) == 0 || p.Matches[0].Selector == "" {
		t.Fatalf("query defaults: %+v", p)
	}
	page = command(`{"op":"snapshot"}`)
	if page.Text != "Fir" || len(page.Controls) != 1 || len(page.Landmarks) != 1 || page.Controls[0].Selector == "" {
		t.Fatalf("defaults changed: %+v", page)
	}
}

func TestBrowserEnvironment(t *testing.T) {
	cfg, err := LoadConfig(configFile(t, `{
		"browser":{"userAgent":"Agent/7", "platform":"TestOS","languages":["fr-CA","fr"],"cookiesEnabled":false},
		"screen":{"width":1200,"height":800,"devicePixelRatio":2},
		"viewport":{"width":390}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	page := fixture(t, "environment.html")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.UserAgent() != "Agent/7" || r.Header.Get("Accept-Language") != "fr-CA,fr;q=0.9" || r.Header.Get("Cookie") != "" {
			t.Errorf("unexpected headers on %s: %v", r.URL.Path, r.Header)
		}
		switch r.URL.Path {
		case "/device.js":
			io.WriteString(w, "const device = navigator.userAgent + '|' + navigator.platform")
		case "/report":
			io.WriteString(w, "reported")
		default:
			w.Header().Set("Set-Cookie", "server=yes")
			page(w, r)
		}
	}))
	defer ts.Close()
	cfg.Origin = ts.URL
	p := do(t, start(t, cfg), Action{Op: "open", URL: "/"})
	if p.Title != "landscape-primary|1200|390|800|2|24" || p.Text != "Agent/7|TestOS|fr-CA|fr-CA,fr|false||reported|1,5|10,000" {
		t.Fatalf("environment mismatch: %+v", p)
	}
}
