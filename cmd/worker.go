package cmd

import (
	"github.com/crzptn/domwisp"
	"github.com/crzptn/domwisp/worker"
	"github.com/spf13/cobra"
)

func newWorkerCommand(cfg *domwisp.Config) *cobra.Command {
	return &cobra.Command{
		Use:   "worker",
		Short: "Read JSON actions from stdin and write snapshots to stdout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := newSession(*cfg)
			if err != nil {
				return err
			}
			defer s.Close()
			return worker.Serve(cmd.Context(), s, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
}
