package status

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "status [file]", "Inspect links, files and storage", cobra.MaximumNArgs(1), func(args []string, opts execution.Options) (int, error) {
		p, err := worktree.Load(true)
		if err != nil {
			return 2, err
		}
		key := ""
		if len(args) > 0 {
			key, err = execution.Path(p.Root, args[0])
			if err != nil {
				return 2, err
			}
		}
		return run(p, key, opts.Mode == "needs-attention")
	})
	c.Flags().Bool("needs-attention", false, "Exit silently with code 0 when action is needed")
	return c
}
