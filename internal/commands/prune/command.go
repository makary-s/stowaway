package prune

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "prune", "Preview or delete removed snapshots", cobra.NoArgs, execution.Files(false, run))
	c.Flags().Bool("dry-run", false, "Preview deletions")
	c.Flags().Bool("dangerous", false, "Delete eligible snapshots")
	c.MarkFlagsMutuallyExclusive("dry-run", "dangerous")
	c.MarkFlagsOneRequired("dry-run", "dangerous")
	return c
}
