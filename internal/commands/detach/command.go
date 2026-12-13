package detach

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int) *cobra.Command {
	return execution.Command(code, "detach [file]", "Make independent working files", cobra.MaximumNArgs(1), execution.Files(false, run))
}
