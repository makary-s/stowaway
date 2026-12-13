package sync

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "sync", "Restore missing links from storage", cobra.NoArgs, execution.Files(true, run))
	execution.StorageFlag(c)
	c.Flags().Bool("force", false, "Replace local files and redirect external file links to the stored snapshots")
	return c
}
