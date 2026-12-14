package hook

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
)

func New(code *int, script string) *cobra.Command {
	c := execution.Command(code, "shell-hook", "Configure Bash reminders", cobra.NoArgs, func(_ []string, opts execution.Options) (int, error) {
		if opts.Mode == "check" {
			return 0, check()
		}
		mode := opts.Mode
		if mode != "" {
			mode = "--" + mode
		}
		return 0, run(mode, script)
	})
	c.Flags().Bool("on", false, "Enable for new Bash sessions")
	c.Flags().Bool("off", false, "Disable the managed hook")
	c.Flags().Bool("check", false, "Internal prompt check")
	c.Flags().MarkHidden("check")
	c.MarkFlagsMutuallyExclusive("on", "off", "check")
	c.Long = `Show whether the Bash hook is enabled in ` + output.Code("~/.bashrc") + `. Get a reminder when shared files are missing on startup, after changing directories or when a plugin detects a branch change.`
	c.Example = `stowaway shell-hook
stowaway shell-hook --on
stowaway shell-hook --off`
	return c
}
