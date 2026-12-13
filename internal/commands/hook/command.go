package hook

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

func New(code *int, script string) *cobra.Command {
	c := execution.Command(code, "shell-hook", "Configure Bash reminders", cobra.NoArgs, func(_ []string, opts execution.Options) (int, error) {
		mode := opts.Mode
		if mode != "" {
			mode = "--" + mode
		}
		return 0, run(mode, script)
	})
	c.Flags().Bool("on", false, "Enable for new Bash sessions")
	c.Flags().Bool("off", false, "Disable the managed hook")
	c.MarkFlagsMutuallyExclusive("on", "off")
	c.Long = `Show whether the Bash hook is enabled in ` + output.Code("~/.bashrc") + `. It reminds you to run ` + output.Code("stowaway status") + ` after a branch change if files need attention.`
	c.Example = `stowaway shell-hook
stowaway shell-hook --on
stowaway shell-hook --off`
	return c
}
