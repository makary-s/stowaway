package mutation

import (
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/storage"
	"stowaway/internal/worktree"
)

// Catalog limits metadata commands to the locked catalog. Switching links
// also needs the working copy and cancellation between individual paths.
func Catalog(run func(*storage.Catalog, []string) (int, error)) execution.Handler {
	return func(args []string, _ execution.Options) (int, error) {
		p, err := worktree.Load(false, worktree.CatalogOnly)
		if err != nil {
			return 2, err
		}
		return execution.WriteCatalog(p, func(stop func() bool) (int, error) {
			if stop() {
				return 2, nil
			}
			return run(p.Storage, args)
		})
	}
}

func Run(needRules bool, run execution.Operation) execution.Handler {
	return func(args []string, opts execution.Options) (int, error) {
		p, err := worktree.Load(needRules, worktree.Change)
		if err != nil {
			return 2, err
		}
		return execution.Write(p, func(stop func() bool) (int, error) {
			if stop() {
				output.Warn("Interrupted before storage changes.")
				return 2, nil
			}
			return run(p, args, opts, stop)
		})
	}
}
