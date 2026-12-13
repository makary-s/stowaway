package storage

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/storage/clone"
	"stowaway/internal/commands/storage/create"
	"stowaway/internal/commands/storage/rename"
	"stowaway/internal/commands/storage/setdefault"
	"stowaway/internal/commands/storage/switchstore"
)

func New(code *int) *cobra.Command {
	stores := &cobra.Command{
		Use:   "storage",
		Short: "Manage named stores",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, args []string) error {
			*code = 2
			return c.Help()
		},
	}
	stores.AddCommand(
		create.New(code),
		clone.New(code),
		rename.New(code),
		setdefault.New(code),
		switchstore.New(code),
	)
	return stores
}
