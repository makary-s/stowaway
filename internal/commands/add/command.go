package add

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "add <file-or-glob>...", "Save ignored files and link them to their snapshots", cobra.MinimumNArgs(1), func(args []string, opts execution.Options) (int, error) {
		p, err := worktree.Load(true)
		if err != nil {
			return 2, err
		}
		keys, problems := selection.Expand(p.Root, filepath.Join(p.Root, p.Scope), args)
		if len(keys) == 0 {
			return reportAdd(problems, nil)
		}
		return execution.Write(p, func(stop func() bool) (int, error) {
			return run(p, keys, opts.Storage, opts.Mode == "force", problems, stop)
		})
	})
	execution.StorageFlag(c)
	c.Flags().Bool("force", false, "Use the working version, including external file links")
	return c
}
