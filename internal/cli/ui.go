package cli

import (
	"context"
	"errors"

	"github.com/spf13/cobra"
)

func newUICmd(opts *options) *cobra.Command {
	return &cobra.Command{
		Use:   "ui",
		Short: "Open the interactive view (default when no command is given)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUI(cmd.Context(), opts)
		},
	}
}

func runUI(ctx context.Context, opts *options) error {
	return errors.New("interactive view not implemented yet")
}
