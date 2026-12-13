package apply

import (
	"errors"
	"fmt"
	"os"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, args []string, opts execution.Options, stop func() bool) (int, error) {
	store, err := batch.Store(p, opts.Storage, false)
	if err != nil {
		return 2, err
	}
	return batch.Run(p, "apply", args, true, stop, func(key string) (batch.Result, error) {
		return update(p, key, store)
	})
}

func update(p *worktree.Tree, key, store string) (batch.Result, error) {
	var none batch.Result
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	work, local, err := p.Inspect(key)
	if err != nil {
		return none, err
	}
	if err := filesystem.RequireFile(snap); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return none, fmt.Errorf("No shared file in %s. Check the path. To find another store, run\nstowaway storage", store)
		}
		return none, err
	}
	if local != nil {
		if local.Mode()&os.ModeSymlink != 0 {
			return none, errors.New("Link kept. Check its target with\nstowaway status " + output.Arg(output.ScopedPath(p.Scope, key)))
		}
		if !local.Mode().IsRegular() {
			return none, errors.New("Expected an ordinary working file.")
		}
		same, err := filesystem.Identical(work, snap)
		if err != nil {
			return none, err
		}
		if !same {
			return none, fmt.Errorf("Working file differs from the snapshot in %s. Move it aside before applying the snapshot.", store)
		}
		return batch.Result{Title: "Already matches the snapshot in " + store, Unchanged: true}, nil
	}
	if _, err := filesystem.CheckedPath(p.Root, key, true); err != nil {
		return none, err
	}
	return batch.Result{Title: "Applied snapshots from " + store + " as local files"}, filesystem.Materialize(snap, work, "")
}
