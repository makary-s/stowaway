package attach

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	return execution.Command(code, "attach [file]", "Reconnect detached files", cobra.MaximumNArgs(1), execution.Files(true, run))
}
