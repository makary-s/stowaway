package apply

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "apply <file>", "Write a snapshot as an ordinary file", cobra.ExactArgs(1), execution.Files(false, run))
	execution.StorageFlag(c)
	return c
}
