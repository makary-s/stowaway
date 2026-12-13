package attach

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "attach [file]", "Resume sharing", cobra.MaximumNArgs(1), execution.Files(true, run))
	c.Long = `Reconnect a detached file to its original store. If the contents differ, both versions are kept separate. Omit the path to try all detached files under this directory.`
	c.Example = `stowaway attach .env`
	return c
}
