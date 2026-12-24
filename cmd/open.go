package cmd

import (
	"encoding/json"
	"errors"
	"net/url"

	"github.com/crzptn/domwisp"
	"github.com/spf13/cobra"
)

func newOpenCommand(defaults *domwisp.Config) *cobra.Command {
	return &cobra.Command{
		Use:     "open URL",
		Short:   "Open a page, write one JSON snapshot and exit",
		Example: "  domwisp open https://example.com/\n  domwisp open /inbox --origin https://app.example",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := *defaults
			if cfg.Origin == "" {
				u, err := url.Parse(args[0])
				if err != nil || u.Host == "" || u.Scheme == "" || u.User != nil {
					return errors.New("provide an absolute URL or set --origin")
				}
				cfg.Origin = u.Scheme + "://" + u.Host
			}
			s, err := newSession(cfg)
			if err != nil {
				return err
			}
			defer s.Close()
			page, err := s.Open(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(page)
		},
	}
}
