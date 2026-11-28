package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/SaumoPal97/flagferry/internal/promote"
	"github.com/SaumoPal97/flagferry/internal/tui"
)

func newUICmd(opts *options) *cobra.Command {
	var (
		backupDir string
		noBackup  bool
	)
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Open the interactive view (default when no command is given)",
		Long: `A grid of every flag in every environment. Pick a source (★) and a target
column, see exactly what differs, mark flags and promote them — with a preview,
a backup of the target's previous state, and verification after writing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if noBackup {
				backupDir = ""
			}
			return runUIWith(cmd.Context(), opts, backupDir)
		},
	}
	cmd.Flags().StringVar(&backupDir, "backup-dir", promote.DefaultBackupDir(), "where to save previous states for undo")
	cmd.Flags().BoolVar(&noBackup, "no-backup", false, "don't save the target's previous state before writing")
	return cmd
}

func runUI(ctx context.Context, opts *options) error {
	return runUIWith(ctx, opts, promote.DefaultBackupDir())
}

func runUIWith(ctx context.Context, opts *options, backupDir string) error {
	return tui.Run(ctx, tui.Options{Open: opts.open, BackupDir: backupDir})
}
