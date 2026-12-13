package prune

import (
	"errors"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "prune", "Preview storage cleanup", cobra.NoArgs, execution.Files(false, run))
	c.Flags().Bool("dry-run", false, "Preview deletions")
	c.Flags().Bool("dangerous", false, "Delete eligible snapshots")
	c.MarkFlagsMutuallyExclusive("dry-run", "dangerous")
	c.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if !cmd.Flags().Changed("dry-run") && !cmd.Flags().Changed("dangerous") {
			return errors.New("Choose a prune mode. To preview deletions, run\nstowaway prune --dry-run")
		}
		return nil
	}
	c.Long = `Start with ` + output.Code("--dry-run") + ` to preview removed snapshots eligible for deletion. Only this working copy is checked. Check other copies yourself before using ` + output.Code("--dangerous") + ` or their links may break.`
	c.Example = `stowaway prune --dry-run`
	return c
}
