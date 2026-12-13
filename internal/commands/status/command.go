package status

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "status [file]", "See what's shared", cobra.MaximumNArgs(1), func(args []string, opts execution.Options) (int, error) {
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
	c.Flags().Bool("needs-attention", false, "Silent check. Exit 0 if action is needed, 1 if clear")
	c.Long = `See which files are shared, missing or independent under this directory. Give a path to inspect its link, ignore rules and storage without changing anything.`
	c.Example = `stowaway status
stowaway status .env`
	return c
}
