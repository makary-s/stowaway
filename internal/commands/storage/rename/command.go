package rename

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	return execution.Command(code, "rename <source> <name>", "Rename a store", cobra.ExactArgs(2), mutation.Catalog(run))
}
