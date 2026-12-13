package apply

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "apply <file>", "Get a copy without sharing edits", cobra.ExactArgs(1), execution.Files(false, run))
	execution.StorageFlag(c)
	c.Long = `Copy a stored file here without linking it. Existing links and files with different contents are protected. To edit a linked file privately, use ` + output.Code("stowaway detach") + ` instead.`
	c.Example = `stowaway apply .env`
	return c
}
