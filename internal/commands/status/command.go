package status

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "status [file...]", "See what's linked, local or missing", cobra.ArbitraryArgs, func(args []string, opts execution.Options) (int, error) {
		p, err := worktree.Load(true)
		if err != nil {
			return 2, err
		}
		return run(p, args, opts.Mode == "needs-attention")
	})
	c.Flags().Bool("needs-attention", false, "Silent check. Exit 0 if action is needed, 1 if clear")
	c.Long = `See which files share edits and which stay local. Select a directory to narrow the list, or a file to see its store, ignore rules and next steps.`
	c.Example = `stowaway status
stowaway status .env
stowaway status services/api/`
	return c
}
