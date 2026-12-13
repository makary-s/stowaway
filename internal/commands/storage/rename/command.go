package rename

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "rename <source> <name>", "Rename a store", cobra.ExactArgs(2), mutation.Catalog(run))
	c.Long = `Change a store’s name without moving its files or breaking links.`
	c.Example = `stowaway storage rename dev sandbox`
	return c
}
