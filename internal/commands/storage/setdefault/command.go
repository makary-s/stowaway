package setdefault

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "set-default <name>", "Select the default store", cobra.ExactArgs(1), mutation.Catalog(run))
	c.Long = `Choose the store used when no links select one. Existing links stay where they are.`
	c.Example = `stowaway storage set-default dev`
	return c
}
