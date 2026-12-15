package drop

import (
	"errors"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "drop [path...]", "Remove links from this working copy", cobra.ArbitraryArgs, execution.Mutation(execution.Files(false, run)))
	c.Args = func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 && cmd.ArgsLenAtDash() == 0 {
			return errors.New("Choose at least one path after --.")
		}
		if len(args) == 0 && cmd.Flags().Changed("forget") {
			return errors.New("Choose specific files for --forget. It can delete the last copy.\n  Example\nstowaway drop .env --keep --forget --dry-run")
		}
		return nil
	}
	c.Long = `Remove file or directory links in this working copy. Without paths, remove all Stowaway links under this directory.

--forget deletes the shared file or entire tree and breaks links elsewhere. Use --keep to retain a local file.`
	c.Example = `# Remove only the local link
stowaway drop .env
# Keep an independent local copy
stowaway drop .env --keep
# Do the same for every Stowaway link under this directory
stowaway drop --keep
# Preview keeping a local copy and deleting the shared file
stowaway drop .env --keep --forget --dry-run`
	execution.JSONFlag(c)
	c.Flags().Bool("keep", false, "Replace links with independent local files")
	c.Flags().Bool("forget", false, "Delete shared versions and break links elsewhere")
	c.Flags().Bool("dry-run", false, "Preview changes without applying them")
	execution.StorageFlag(c)
	return c
}
