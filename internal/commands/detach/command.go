package detach

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "detach [file]", "Pause sharing and edit locally", cobra.MaximumNArgs(1), execution.Files(false, run))
	c.Long = `Replace a shared link with a private copy of the file. Edits here will no longer affect other copies. Omit the path to detach all linked files under this directory.`
	c.Example = `stowaway detach .env`
	return c
}
