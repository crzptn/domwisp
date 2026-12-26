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
	var opts options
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
	opts.bind(flags)

	worker := newWorkerCommand(&cfg)
	open := newOpenCommand(&cfg)
	load := func(cmd *cobra.Command, _ []string) error {
		var err error
		cfg, err = opts.config(cmd.Flags(), version)
		return err
	}
	root.PreRunE, worker.PreRunE, open.PreRunE = load, load, load
	root.RunE = worker.RunE
	root.AddCommand(worker, open, newVersionCommand(version, commit, date))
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
