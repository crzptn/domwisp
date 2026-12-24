// Package cmd exposes the domwisp CLI as a reusable Cobra command.
package cmd

import (
	"encoding/hex"
	"errors"
	"os"

	"github.com/crzptn/domwisp"
	"github.com/spf13/cobra"
)

// NewRootCommand returns an independent command tree. It can run on its own
// or be registered under another application's Cobra root.
func NewRootCommand() *cobra.Command {
	return NewRootCommandWithVersion("dev", "unknown", "unknown")
}

// NewRootCommandWithVersion attaches release metadata to the CLI.
func NewRootCommandWithVersion(version, commit, date string) *cobra.Command {
	var cfg domwisp.Config
	root := &cobra.Command{
		Use:               "domwisp",
		Version:           version,
		Short:             "Browse pages from a terminal or a background agent",
		Long:              "Run a JSON Lines worker by default, or use open to read a single page.",
		Example:           "  domwisp worker --origin https://example.com --allow-external\n  domwisp open https://example.com/",
		Args:              cobra.NoArgs,
		SilenceUsage:      true,
		SilenceErrors:     true,
		CompletionOptions: cobra.CompletionOptions{DisableDefaultCmd: true},
	}
	flags := root.PersistentFlags()
	flags.StringVar(&cfg.Origin, "origin", "", "primary site origin (required for the worker)")
	flags.BoolVar(&cfg.AllowExternal, "allow-external", false, "allow navigation to external public HTTPS pages")
	flags.BoolVar(&cfg.AllowPost, "allow-post", false, "allow POST on the primary origin, including from scripts")
	flags.StringVar(&cfg.Profile, "profile", "", "encrypted session file (requires DOMWISP_KEY)")

	worker := newWorkerCommand(&cfg)
	root.RunE = worker.RunE
	root.AddCommand(worker, newOpenCommand(&cfg), newVersionCommand(version, commit, date))
	return root
}

// Read CLI secrets only when a command actually opens a persistent session.
func newSession(cfg domwisp.Config) (*domwisp.Session, error) {
	if cfg.Origin == "" {
		return nil, errors.New("--origin is required for the worker")
	}
	if cfg.Profile != "" {
		value, ok := os.LookupEnv("DOMWISP_KEY")
		if !ok {
			value = os.Getenv("AGENT_WEB_KEY") // Compatibility with pre-rename profiles.
		}
		key, err := hex.DecodeString(value)
		if err != nil || len(key) != 32 {
			return nil, errors.New("DOMWISP_KEY must be 64 hex digits")
		}
		cfg.Key = key
	}
	return domwisp.New(cfg)
}
