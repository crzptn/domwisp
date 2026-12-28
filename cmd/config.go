package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/crzptn/domwisp"
	"github.com/spf13/pflag"
)

type options struct {
	path string
	domwisp.Config
}

func (o *options) bind(f *pflag.FlagSet) {
	f.StringVar(&o.path, "config", "", "JSON preferences file (default ~/.domwisp/config.json)")
	f.StringVar(&o.Origin, "origin", "", "primary site origin (required for the worker)")
	f.StringVar(&o.Profile, "profile", "", "encrypted session file (requires DOMWISP_KEY)")
	f.BoolVar(&o.AllowExternal, "allow-external", false, "allow navigation to external public HTTPS pages")
	f.BoolVar(&o.AllowPost, "allow-post", false, "allow POST on the primary origin and approved request origins")
	f.StringArrayVar(&o.Uploads.Directories, "upload-dir", nil, "allow local uploads from this directory (repeatable)")
	f.BoolVar(&o.Uploads.AllowExternal, "allow-external-uploads", false, "allow upload sources on public HTTPS sites")
	f.Int64Var(&o.Uploads.MaxSize, "upload-max-size", 0, "maximum combined file bytes per upload (default 10 MiB)")
	f.StringArrayVar(&o.JavaScript.ScriptOrigins, "script-origin", nil, "allow classic scripts from this HTTPS origin (repeatable)")
	f.StringArrayVar(&o.JavaScript.RequestOrigins, "request-origin", nil, "allow cookie-free fetch and XHR to this HTTPS origin (repeatable)")
	f.StringVar(&o.JavaScript.Timers, "timers", "", "page timers: virtual (default) or real")
	f.IntVar(&o.JavaScript.MaxConcurrentRequests, "max-concurrent-requests", 0, "parallel fetch and XHR requests (default 6)")
	f.StringVar(&o.Browser.UserAgent, "user-agent", "", "HTTP and JavaScript user agent")
	f.StringVar(&o.Browser.Platform, "platform", "", "navigator.platform")
	f.StringVar(&o.Browser.Language, "language", "", "preferred language")
	f.BoolVar(&o.Snapshot.Selectors, "selectors", false, "include CSS selectors in responses")
	f.IntVar(&o.Snapshot.Limit, "snapshot-limit", 0, "default text and HTML character limit")
}

func readConfig(path string) (domwisp.Config, error) {
	if path != "" {
		return domwisp.LoadConfig(path)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return domwisp.Config{}, nil
	}
	cfg, err := domwisp.LoadConfig(filepath.Join(home, ".domwisp", "config.json"))
	if errors.Is(err, os.ErrNotExist) {
		return domwisp.Config{}, nil
	}
	return cfg, err
}

func (o *options) config(f *pflag.FlagSet, version string) (domwisp.Config, error) {
	for _, name := range []string{
		"config", "allow-post", "allow-external", "user-agent", "platform", "language", "selectors", "snapshot-limit",
		"upload-dir", "allow-external-uploads", "upload-max-size", "script-origin", "request-origin", "timers", "max-concurrent-requests",
	} {
		key := "DOMWISP_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		if value, ok := os.LookupEnv(key); ok && !f.Changed(name) {
			if err := f.Set(name, value); err != nil {
				return domwisp.Config{}, fmt.Errorf("%s: %w", key, err)
			}
		}
	}
	cfg, err := readConfig(o.path)
	if err != nil {
		return domwisp.Config{}, err
	}
	cfg.Origin, cfg.Profile = o.Origin, o.Profile
	if f.Changed("allow-post") {
		cfg.AllowPost = o.AllowPost
	}
	if f.Changed("allow-external") {
		cfg.AllowExternal = o.AllowExternal
	}
	if f.Changed("upload-dir") {
		cfg.Uploads.Directories = o.Uploads.Directories
	}
	if f.Changed("allow-external-uploads") {
		cfg.Uploads.AllowExternal = o.Uploads.AllowExternal
	}
	if f.Changed("upload-max-size") {
		cfg.Uploads.MaxSize = o.Uploads.MaxSize
	}
	if f.Changed("script-origin") {
		cfg.JavaScript.ScriptOrigins = o.JavaScript.ScriptOrigins
	}
	if f.Changed("request-origin") {
		cfg.JavaScript.RequestOrigins = o.JavaScript.RequestOrigins
	}
	if f.Changed("timers") {
		cfg.JavaScript.Timers = o.JavaScript.Timers
	}
	if f.Changed("max-concurrent-requests") {
		cfg.JavaScript.MaxConcurrentRequests = o.JavaScript.MaxConcurrentRequests
	}
	if f.Changed("user-agent") {
		cfg.Browser.UserAgent = o.Browser.UserAgent
	} else if cfg.Browser.UserAgent == "" && version != "" && version != "dev" {
		cfg.Browser.UserAgent = "domwisp/" + strings.TrimPrefix(version, "v")
	}
	if f.Changed("platform") {
		cfg.Browser.Platform = o.Browser.Platform
	}
	if f.Changed("language") {
		cfg.Browser.Language = o.Browser.Language
	}
	if f.Changed("selectors") {
		cfg.Snapshot.Selectors = o.Snapshot.Selectors
	}
	if f.Changed("snapshot-limit") {
		cfg.Snapshot.Limit = o.Snapshot.Limit
	}
	return cfg, nil
}
