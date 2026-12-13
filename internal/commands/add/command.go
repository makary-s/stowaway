package add

import (
	"path/filepath"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

func New(code *int) *cobra.Command {
	c := execution.Command(code, "add <file-or-glob>...", "Share ignored files", cobra.MinimumNArgs(1), func(args []string, opts execution.Options) (int, error) {
		p, err := worktree.Load(true)
		if err != nil {
			return 2, err
		}
		keys, problems := selection.Expand(p.Root, filepath.Join(p.Root, p.Scope), args)
		if len(keys) == 0 {
			reportBlocked(p.Scope, problems, nil, nil)
			return 2, nil
		}
		return execution.Write(p, func(stop func() bool) (int, error) {
			return run(p, keys, opts.Storage, opts.Mode == "force", problems, stop)
		})
	})
	execution.StorageFlag(c)
	c.Flags().Bool("force", false, "Use the working version, including external file links")
	c.Long = `Save each ignored file and replace it with a link to the stored version. Quote patterns so Stowaway expands them. If a file conflicts, nothing is added.

With ` + output.Code("--force") + `, your working version replaces the shared one in every linked copy. External links are redirected, leaving their original targets alone.`
	c.Example = `stowaway add .env
stowaway add 'services/*/.env.local'`
	return c
}
