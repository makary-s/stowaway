package prune

import (
	"errors"

	"golang.org/x/sys/unix"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, _ []string, opts execution.Options, stop func() bool) (int, error) {
	if opts.Mode != "dangerous" && opts.Mode != "dry-run" {
		return 2, invalidMode()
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
		previewNotice()
	}
	return batch.Run(p.Scope, "prune", keys, false, stop, func(key string) (result, error) {
		return update(p, key, store, opts.Mode == "dry-run")
	}, describe, nil)
}

type action uint8

const (
	wouldClear action = iota + 1
	cleared
	stillLinked
	wouldDelete
	deleted
)

type result struct {
	action action
	store  string
}

func update(p *worktree.Tree, key, store string, preview bool) (result, error) {
	var none result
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
			return result{action: wouldClear, store: store}, nil
		}
		return result{action: cleared, store: store}, p.Storage.FinishPrune(store, key)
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
			return result{action: stillLinked}, nil
		}
		return none, errors.New("Unexpected entry at removed path")
	}
	if preview {
		return result{action: wouldDelete, store: store}, nil
	}
	if err := unix.Unlink(snap); err != nil {
		return none, err
	}
	return result{action: deleted, store: store}, p.Storage.FinishPrune(store, key)
}
