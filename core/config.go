package core

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"

	"golang.org/x/net/http/httpguts"
	"golang.org/x/text/language"
)

// Config is supplied by the trusted host, never by page scripts or agent actions.
type Config struct {
	Origin        string
	AllowExternal bool // allow explicit GET navigation to external HTTPS sites
	AllowPost     bool
	Profile       string // optional encrypted cookies and localStorage for one user and origin
	Key           []byte // 32 random bytes when Profile is set
	Browser       BrowserConfig
	JavaScript    JavaScriptConfig
	Screen        Screen
	Viewport      Viewport
	Snapshot      SnapshotConfig
	Uploads       UploadConfig
}

// JavaScriptConfig sets the session clock and request limits.
// Timers defaults to "virtual". Use "real" to run timers between actions.
// Classic scripts and module imports share the script limits per action.
type JavaScriptConfig struct {
	ScriptOrigins         []string `json:"scriptOrigins"`  // Additional HTTPS origins for scripts on the primary site.
	RequestOrigins        []string `json:"requestOrigins"` // Public HTTPS origins for cookie-free fetch and XHR on the primary site.
	Timers                string   `json:"timers"`
	MaxConcurrentRequests int      `json:"maxConcurrentRequests"` // Zero uses six.
	MaxScriptRequests     int      `json:"maxScriptRequests"`     // Zero uses 128.
	MaxScriptBytes        int64    `json:"maxScriptBytes"`        // Zero uses 32 MiB after decompression.
}

// UploadConfig grants file access to explicit upload actions on the primary
// origin. MaxSize limits the combined file bytes per selection or multipart
// request. Zero uses 10 MiB.
type UploadConfig struct {
	Directories   []string `json:"directories"`
	AllowExternal bool     `json:"allowExternal"`
	MaxSize       int64    `json:"maxSize"`
}

// BrowserConfig sets the identity shared by HTTP requests and navigator.
// Language takes precedence over the first entry in Languages.
type BrowserConfig struct {
	UserAgent      string   `json:"userAgent"`
	Platform       string   `json:"platform"`
	Language       string   `json:"language"`
	Languages      []string `json:"languages"`
	CookiesEnabled *bool    `json:"cookiesEnabled"` // Nil enables cookies.
}

// Screen sets the dimensions and pixel density exposed to page scripts.
type Screen struct {
	Width            int     `json:"width"`
	Height           int     `json:"height"`
	DevicePixelRatio float64 `json:"devicePixelRatio"`
	ColorDepth       int     `json:"colorDepth"`
}

// Viewport sets window dimensions in CSS pixels. Each missing dimension
// inherits an explicit screen dimension, then falls back to 1280 by 720.
type Viewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// SnapshotConfig sets defaults for responses. Zero limits use the built-in maxima.
type SnapshotConfig struct {
	Selectors      bool `json:"selectors"`
	Limit          int  `json:"limit"`
	ControlsLimit  int  `json:"controlsLimit"`
	LandmarksLimit int  `json:"landmarksLimit"`
}

func defaultPlatform() string {
	switch runtime.GOOS {
	case "windows":
		return "Win32"
	case "darwin":
		return "MacIntel"
	case "linux":
		switch runtime.GOARCH {
		case "amd64":
			return "Linux x86_64"
		case "arm64":
			return "Linux aarch64"
		}
		return "Linux " + runtime.GOARCH
	}
	return runtime.GOOS + " " + runtime.GOARCH
}

func (b *BrowserConfig) resolve() error {
	b.UserAgent = cmp.Or(b.UserAgent, "domwisp/0.1")
	if !httpguts.ValidHeaderFieldValue(b.UserAgent) || strings.TrimSpace(b.UserAgent) != b.UserAgent {
		return errors.New("invalid browser.userAgent")
	}
	b.Platform = cmp.Or(b.Platform, defaultPlatform())
	b.CookiesEnabled = new(b.CookiesEnabled == nil || *b.CookiesEnabled)
	if b.Language == "" && len(b.Languages) > 0 {
		b.Language = b.Languages[0]
	}
	b.Language = cmp.Or(b.Language, "en-US")
	langs := []string{b.Language}
	if len(b.Languages) == 0 {
		if base, _, ok := strings.Cut(b.Language, "-"); ok {
			langs = append(langs, base)
		}
	}
	for _, lang := range b.Languages {
		if !slices.Contains(langs, lang) {
			langs = append(langs, lang)
		}
	}
	for _, lang := range langs {
		if _, err := language.Parse(lang); err != nil || strings.Contains(lang, "_") {
			return fmt.Errorf("invalid browser language %q", lang)
		}
	}
	b.Languages = langs
	return nil
}

func (b BrowserConfig) acceptLanguage() string {
	var out strings.Builder
	out.WriteString(b.Language)
	for i, lang := range b.Languages[1:] {
		fmt.Fprintf(&out, ",%s;q=0.%d", lang, max(1, 9-i))
	}
	return out.String()
}

func (cfg *Config) resolve() error {
	js := &cfg.JavaScript
	js.Timers = cmp.Or(js.Timers, "virtual")
	if js.Timers != "virtual" && js.Timers != "real" {
		return errors.New("javascript.timers must be virtual or real")
	}
	js.MaxConcurrentRequests = cmp.Or(js.MaxConcurrentRequests, 6)
	if js.MaxConcurrentRequests < 1 || js.MaxConcurrentRequests > maxRequests {
		return fmt.Errorf("javascript.maxConcurrentRequests must be 1 to %d", maxRequests)
	}
	js.MaxScriptRequests = cmp.Or(js.MaxScriptRequests, 128)
	js.MaxScriptBytes = cmp.Or(js.MaxScriptBytes, 32<<20)
	if js.MaxScriptRequests < 0 || js.MaxScriptBytes < 0 {
		return errors.New("javascript.maxScriptRequests and maxScriptBytes must be nonnegative")
	}
	cfg.Uploads.MaxSize = cmp.Or(cfg.Uploads.MaxSize, 10<<20)
	if cfg.Uploads.MaxSize < 0 || cfg.Uploads.MaxSize > math.MaxInt-maxBody {
		return errors.New("invalid uploads.maxSize")
	}
	if err := cfg.Browser.resolve(); err != nil {
		return err
	}
	v, s := &cfg.Viewport, &cfg.Screen
	v.Width = cmp.Or(v.Width, s.Width, 1280)
	v.Height = cmp.Or(v.Height, s.Height, 720)
	s.Width = cmp.Or(s.Width, 1920)
	s.Height = cmp.Or(s.Height, 1080)
	s.ColorDepth = cmp.Or(s.ColorDepth, 24)
	s.DevicePixelRatio = cmp.Or(s.DevicePixelRatio, 1)
	if s.Width < 1 || s.Height < 1 || v.Width < 1 || v.Height < 1 || s.ColorDepth < 1 {
		return errors.New("screen and viewport settings must be positive")
	}
	if s.DevicePixelRatio <= 0 || math.IsNaN(s.DevicePixelRatio) || math.IsInf(s.DevicePixelRatio, 0) {
		return errors.New("screen.devicePixelRatio must be finite and positive")
	}
	snap := &cfg.Snapshot
	snap.Limit = cmp.Or(snap.Limit, maxSnapshotBytes)
	snap.ControlsLimit = cmp.Or(snap.ControlsLimit, maxControls)
	snap.LandmarksLimit = cmp.Or(snap.LandmarksLimit, maxLandmarks)
	return validateLimits(snap.Limit, snap.ControlsLimit, snap.LandmarksLimit)
}
