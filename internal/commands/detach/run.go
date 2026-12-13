package detach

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
		keys, err = p.Storage.AllKeys()
		if err != nil {
			return 2, err
		}
	}
	return batch.Run(p.Scope, "detach", keys, len(args) > 0, stop, func(key string) (result, error) {
		return update(p, key, len(args) == 0)
	}, describe, describeFailure)
}

var errNotShared = errors.New("not a shared link")

type result string // Store the file was detached from.

func update(p *worktree.Tree, key string, multiple bool) (result, error) {
	var none result
	owner, err := p.LinkedStore(key)
	if err != nil {
		return none, err
	}
	if owner == "" {
		if multiple {
			return none, nil
		}
		return none, errNotShared
	}
	store := owner
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	work, _, err := p.Inspect(key)
	if err != nil {
		return none, err
	}
	if err := filesystem.RequireFile(snap); err != nil {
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
		return none, errors.New("Link target changed")
	}
	if err := p.Storage.MarkDetached(key, true, store); err != nil {
		return none, err
	}
	if err := filesystem.Materialize(snap, work, previous); err != nil {
		if current, e := os.Readlink(work); e == nil && current == previous {
			return none, errors.Join(err, p.Storage.MarkDetached(key, false, ""))
		}
		return none, err
	}
	return result(store), nil
}
