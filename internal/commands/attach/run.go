package attach

import (
	"errors"
	"os"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, args []string, _ execution.Options, stop func() bool) (int, error) {
	keys := args
	var err error
	if len(args) == 0 {
		keys, err = p.Storage.ListDetached()
		if err != nil {
			return 2, err
		}
	}
	return batch.Run(p.Scope, "attach", keys, len(args) > 0, stop, func(key string) (result, error) {
		return update(p, key, len(args) == 0)
	}, describe, describeFailure)
}

var (
	errExcluded      = errors.New("excluded from sync")
	errNotDetached   = errors.New("file is not detached")
	errOutsideIgnore = errors.New("outside ignore rules")
	errOtherLink     = errors.New("link points elsewhere")
)

type storeError struct {
	store string
	cause error
}

func (e *storeError) Error() string { return e.cause.Error() }
func (e *storeError) Unwrap() error { return e.cause }

type result struct {
	reattachedTo  string
	outsideIgnore bool
}

func update(p *worktree.Tree, key string, multiple bool) (result, error) {
	var none result
	store := p.Storage.DetachedStore(key)
	if store == "" {
		if multiple {
			return none, nil
		}
		return none, errNotDetached
	}
	if p.Storage.Removed(store, key) {
		return none, &storeError{store, errExcluded}
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return none, err
	}
	if !ignored {
		if multiple {
			return result{outsideIgnore: true}, nil
		}
		return none, errOutsideIgnore
	}
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	work, local, err := p.Inspect(key)
	if err != nil {
		return none, err
	}
	if err := filesystem.RequireFile(snap); err != nil {
		return none, err
	}
	switch {
	case local == nil:
		if _, err := filesystem.CheckedPath(p.Root, key, true); err != nil {
			return none, err
		}
		if err := os.Symlink(snap, work); err != nil {
			return none, err
		}
	case local.Mode().IsRegular():
		if err := filesystem.ConnectFile(work, snap); err != nil {
			return none, &storeError{store, err}
		}
	case local.Mode()&os.ModeSymlink != 0:
		owner, err := p.LinkedStore(key)
		if err != nil {
			return none, err
		}
		if owner != store {
			return none, errOtherLink
		}
	default:
		return none, errors.New("A working entry already occupies the destination.")
	}
	return result{reattachedTo: store}, p.Storage.MarkDetached(key, false, "")
}
