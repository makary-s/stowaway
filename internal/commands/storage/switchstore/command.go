package switchstore

import (
	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/commands/storage/internal/mutation"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	handle := mutation.Run(true, func(p *worktree.Tree, args []string, opts execution.Options, stop func() bool) (int, error) {
		return run(p, args[0], opts.Mode == "force", stop)
	})
	c := execution.Command(code, "switch <name>", "Redirect existing links", cobra.ExactArgs(1), handle)
	c.Flags().Bool("force", false, "Switch links even when multiple stores are in use")
	c.Long = `Redirect existing links under this directory to another store. Check the target first. To restore missing links afterwards, run ` + output.Code("stowaway") + `.`
	c.Example = `stowaway storage switch dev`
	return c
}
