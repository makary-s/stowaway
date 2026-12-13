package setdefault

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	return execution.Command(code, "set-default <name>", "Select the default store", cobra.ExactArgs(1), mutation.Catalog(run))
}
