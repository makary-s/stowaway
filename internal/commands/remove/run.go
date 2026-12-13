package remove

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
		if errors.Is(err, os.ErrNotExist) {
			return none, fmt.Errorf("No shared file in %s. Check the path and store with\nstowaway status %s", store, output.Arg(output.ScopedPath(p.Scope, key)))
		}
		return none, err
	}
	owner, err := p.LinkedStore(key)
	if err != nil {
		return none, err
	}
	removed := p.Storage.Removed(store, key)
	if owner != store {
		title := "Excluded from sync in " + store
		if removed {
			title = "Already excluded from sync in " + store
		}
		if owner != "" {
			title += " — edits here still shared with " + owner
		} else {
			title += " — local path unchanged"
		}
		return batch.Result{Title: title, Unchanged: removed}, p.Storage.MarkRemoved(store, key, true)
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
		return none, errors.New("Link changed. Before removing it, run\nstowaway status")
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
		return none, fmt.Errorf("Could not make a private copy. %w\nBefore editing, run\nstowaway status", err)
	}
	return batch.Result{Title: "Private here · sync stopped in " + store + " · other links kept"}, nil
}
