package detach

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

func run(p *worktree.Tree, args []string, _ execution.Options, stop func() bool) (int, error) {
	keys := args
	var err error
	if len(args) == 0 {
		keys, err = p.Storage.AllKeys()
		if err != nil {
			return 2, err
		}
	}
	return batch.Run(p, "detach", keys, len(args) > 0, stop, func(key string) (batch.Result, error) {
		return update(p, key, len(args) == 0)
	})
}

func update(p *worktree.Tree, key string, multiple bool) (batch.Result, error) {
	var none batch.Result
	owner, err := p.LinkedStore(key)
	if err != nil {
		return none, err
	}
	if owner == "" {
		if multiple {
			return none, nil
		}
		return none, errors.New("This path is not a shared link. Inspect it with\nstowaway status " + output.Arg(output.ScopedPath(p.Scope, key)))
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
		return none, fmt.Errorf("Link target changed: %s", key)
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
	return batch.Result{Title: "Detached from " + store + " — local copies kept"}, nil
}
