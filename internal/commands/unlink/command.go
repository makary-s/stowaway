package unlink

import (
	"errors"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "unlink [path...]", "Remove links, keeping files in storage", cobra.ArbitraryArgs, execution.Mutation(execution.Files(false, run)))
	c.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 && cmd.Flags().Changed("forget") {
			return errors.New("Choose specific files for --forget. It can delete the last copy.\n  Example\nstowaway unlink .env --keep --forget --dry-run")
		}
		return nil
	}
	c.Long = `Remove file or directory links in this working copy. Without paths, unlink all connected files under this directory.

--forget deletes the shared file or entire tree and breaks links elsewhere. Use --keep to retain a local file.`
	c.Example = `stowaway unlink .env
stowaway unlink .env --keep
stowaway unlink --keep
stowaway unlink .env --keep --forget --dry-run`
	execution.JSONFlag(c)
	c.Flags().Bool("keep", false, "Replace links with independent local files")
	c.Flags().Bool("forget", false, "Delete the shared versions in storage")
	c.Flags().Bool("dry-run", false, "Preview changes without applying them")
	execution.StorageFlag(c)
	return c
}
