package create

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	return execution.Command(code, "create <name>", "Create an empty store", cobra.ExactArgs(1), mutation.Catalog(run))
}
