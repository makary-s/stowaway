package remove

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
	return batch.Run(p.Scope, "remove", args, true, stop, func(key string) (result, error) {
		return update(p, key, store)
	}, describe, failureText(store))
}

var (
	errMissingSnapshot = errors.New("missing snapshot")
	errLinkChanged     = errors.New("link changed")
)

type privateCopyError struct{ cause error }

func (e *privateCopyError) Error() string { return e.cause.Error() }
func (e *privateCopyError) Unwrap() error { return e.cause }

type result struct {
	store, owner   string
	alreadyRemoved bool
}

func update(p *worktree.Tree, key, store string) (result, error) {
	var none result
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	if err := filesystem.RequireFile(snap); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return none, errMissingSnapshot
		}
		return none, err
	}
	owner, err := p.LinkedStore(key)
	if err != nil {
		return none, err
	}
	removed := p.Storage.Removed(store, key)
	if owner != store {
		return result{store: store, owner: owner, alreadyRemoved: removed}, p.Storage.MarkRemoved(store, key, true)
	}

	work, _, err := p.Inspect(key)
	if err != nil {
		return none, err
	}
	previous, err := os.Readlink(work)
	if err != nil {
		return none, err
	}
	owner, err = p.LinkedStore(key)
	if err != nil {
		return none, err
	}
	if owner != store {
		return none, errLinkChanged
	}
	// Record the store before replacing its last link. After an interruption,
	// repeating remove must still make a surviving link private.
	if err := p.Storage.MarkRemoved(store, key, true); err != nil {
		return none, err
	}
	if err := filesystem.Materialize(snap, work, previous); err != nil {
		if !removed && filesystem.PointsTo(work, previous) {
			err = errors.Join(err, p.Storage.MarkRemoved(store, key, false))
		}
		return none, &privateCopyError{err}
	}
	return result{store: store, owner: owner}, nil
}
