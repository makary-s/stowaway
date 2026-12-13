package prune

import (
	"errors"
	"fmt"

	"golang.org/x/sys/unix"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, _ []string, opts execution.Options, stop func() bool) (int, error) {
	if opts.Mode != "dangerous" && opts.Mode != "dry-run" {
		return 2, errors.New("Choose exactly one of " + output.ErrorCode("--dry-run") + " or " + output.ErrorCode("--dangerous") + ".")
	}
	store, err := batch.Store(p, "", false)
	if err != nil {
		return 2, err
	}
	keys, err := p.Storage.Keys(store)
	if err != nil {
		return 2, err
	}
	if opts.Mode == "dry-run" && len(keys) > 0 {
		output.Say("Preview only. Check links in other working copies before deleting snapshots.")
	}
	return batch.Run(p, "prune", keys, false, stop, func(key string) (batch.Result, error) {
		return update(p, key, store, opts.Mode == "dry-run")
	})
}

func update(p *worktree.Tree, key, store string, preview bool) (batch.Result, error) {
	var none batch.Result
	if !p.Storage.Removed(store, key) {
		return none, nil
	}
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	_, local, err := p.Inspect(key)
	if err != nil {
		return none, err
	}
	info, err := filesystem.Entry(snap)
	if err != nil {
		return none, err
	}
	if info == nil {
		// A previous prune may have stopped between unlink and saving the metadata.
		if preview {
			return batch.Result{Title: "Would clear records for missing snapshots in " + store, Unchanged: true}, nil
		}
		return batch.Result{Title: "Cleared records for missing snapshots in " + store}, p.Storage.FinishPrune(store, key)
	}
	if err := filesystem.RequireFile(snap); err != nil {
		return none, err
	}
	if local != nil && !local.Mode().IsRegular() {
		owner, err := p.LinkedStore(key)
		if err != nil {
			return none, err
		}
		if owner == store {
			return batch.Result{Title: "Kept: still linked in this working copy", Unchanged: true}, nil
		}
		return none, fmt.Errorf("Unexpected entry at removed path: %s", key)
	}
	if preview {
		return batch.Result{Title: "Would delete snapshots from " + store, Unchanged: true}, nil
	}
	if err := unix.Unlink(snap); err != nil {
		return none, err
	}
	return batch.Result{Title: "Deleted snapshots from " + store}, p.Storage.FinishPrune(store, key)
}
