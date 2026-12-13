package hook

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
)

func New(code *int, script string) *cobra.Command {
	c := execution.Command(code, "shell-hook", "Inspect or configure the Bash hook", cobra.NoArgs, func(_ []string, opts execution.Options) (int, error) {
		mode := opts.Mode
		if mode != "" {
			mode = "--" + mode
		}
		return 0, run(mode, script)
	})
	c.Flags().Bool("on", false, "Enable for new Bash sessions")
	c.Flags().Bool("off", false, "Disable the managed hook")
	c.MarkFlagsMutuallyExclusive("on", "off")
	return c
}
