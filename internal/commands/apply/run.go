package apply

import (
	"errors"
	"os"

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
	return batch.Run(p.Scope, "apply", args, true, stop, func(key string) (result, error) {
		return update(p, key, store)
	}, describe, failureText(store))
}

var (
	errMissingSnapshot = errors.New("missing snapshot")
	errLink            = errors.New("working entry is a symlink")
	errDifferent       = errors.New("working file differs")
)

type result struct {
	store     string
	identical bool
}

func update(p *worktree.Tree, key, store string) (result, error) {
	var none result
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
			return none, errMissingSnapshot
		}
		return none, err
	}
	if local != nil {
		if local.Mode()&os.ModeSymlink != 0 {
			return none, errLink
		}
		if !local.Mode().IsRegular() {
			return none, errors.New("Expected an ordinary working file.")
		}
		same, err := filesystem.Identical(work, snap)
		if err != nil {
			return none, err
		}
		if !same {
			return none, errDifferent
		}
		return result{store: store, identical: true}, nil
	}
	if _, err := filesystem.CheckedPath(p.Root, key, true); err != nil {
		return none, err
	}
	return result{store: store}, filesystem.Materialize(snap, work, "")
}
