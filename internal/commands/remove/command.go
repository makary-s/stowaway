package remove

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "remove <file>", "Exclude a path from future syncs", cobra.ExactArgs(1), execution.Files(false, run))
	execution.StorageFlag(c)
	return c
}
