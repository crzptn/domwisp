package core

import (
	"net/http"
	"net/url"
	"testing"
	"time"
)

func TestCookieMaxAgeBecomesAbsolute(t *testing.T) {
	u, err := url.Parse("https://app.example/")
	if err != nil {
		t.Fatal(err)
	}
	p, err := newProfile(u, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	earliest := time.Now().Add(time.Hour)
	p.SetCookies(u, []*http.Cookie{{Name: "pref", Value: "blue", MaxAge: 3600}})
	if len(p.records) != 1 || p.records[0].MaxAge != 0 || p.records[0].Expires.Before(earliest) || p.records[0].Expires.After(time.Now().Add(time.Hour)) {
		t.Fatal("restoring a profile must not reset the lifetime of a cookie")
	}
}
