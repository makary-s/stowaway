package create

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/storage/internal/mutation"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "create <name>", "Create an empty store", cobra.ExactArgs(1), mutation.Catalog(run))
	c.Long = `Create an empty store for a separate set of shared files.`
	c.Example = `stowaway storage create dev`
	return c
}
