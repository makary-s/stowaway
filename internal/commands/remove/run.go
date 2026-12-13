package remove

import (
	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, args []string, opts execution.Options, stop func() bool) (int, error) {
	store, err := batch.Store(p, opts.Storage, false)
	if err != nil {
		return 2, err
	}
	return batch.Run(p, "remove", args, true, stop, func(key string) (batch.Result, error) {
		return update(p, key, store)
	})
}

func update(p *worktree.Tree, key, store string) (batch.Result, error) {
	var none batch.Result
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	if err := filesystem.RequireFile(snap); err != nil {
		return none, err
	}
	if p.Storage.Removed(store, key) {
		return batch.Result{Title: "Already excluded from sync in " + store, Unchanged: true}, nil
	}
	return batch.Result{Title: "Excluded from sync in " + store + " — snapshot kept"}, p.Storage.MarkRemoved(store, key, true)
}
