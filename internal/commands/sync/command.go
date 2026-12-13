package sync

import (
	"errors"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "sync", "Restore missing shared files", cobra.NoArgs, execution.Files(true, run))
	c.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return nil
		}
		message := "sync doesn't accept file paths. It restores missing links under this directory."
		if cmd.Flags().Changed("force") {
			message += "\n  Warning: " + output.ErrorCode("--force") + " can overwrite local files in all subdirectories."
		}
		return execution.UsageError(cmd, errors.New(message))
	}
	execution.StorageFlag(c)
	c.Flags().Bool("force", false, "Replace local files and redirect external file links to the stored snapshots")
	c.Long = `Restore missing links under this directory. Existing local files are protected. Detached, removed and non-ignored paths are skipped.

With ` + output.Code("--force") + `, the stored version wins across this directory and its subdirectories. Local contents can be lost. External link targets stay in place.`
	c.Example = "stowaway sync"
	return c
}
