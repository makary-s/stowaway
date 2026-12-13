package clone

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "clone <source> <name>", "Copy a store", cobra.ExactArgs(2), mutation.Catalog(run))
	c.Long = `Copy a store into a new independent store. Existing links stay where they are.`
	c.Example = `stowaway storage clone default dev`
	return c
}
