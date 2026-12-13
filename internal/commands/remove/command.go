package remove

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "remove <file>", "Stop sharing and keep a local copy", cobra.ExactArgs(1), execution.Files(false, run))
	execution.StorageFlag(c)
	c.Long = `Stop restoring this file from the selected store in all working copies. Replace its link here with a private copy. The stored file and links elsewhere stay intact.
To work privately here without changing future syncs elsewhere, use ` + output.Code("stowaway detach") + `.`
	c.Example = `stowaway remove .env`
	return c
}
