package attach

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
		keys, err = p.Storage.ListDetached()
		if err != nil {
			return 2, err
		}
	}
	return batch.Run(p, "attach", keys, len(args) > 0, stop, func(key string) (batch.Result, error) {
		return update(p, key, len(args) == 0)
	})
}

func update(p *worktree.Tree, key string, multiple bool) (batch.Result, error) {
	var none batch.Result
	store := p.Storage.DetachedStore(key)
	if store == "" {
		if multiple {
			return none, nil
		}
		return none, errors.New("This file is not detached. Inspect it with\nstowaway status " + output.Arg(output.ScopedPath(p.Scope, key)))
	}
	if p.Storage.Removed(store, key) {
		return none, fmt.Errorf("Excluded from sync in %s. Check the local file with\nstowaway status %s", store, output.Arg(output.ScopedPath(p.Scope, key)))
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return none, err
	}
	if !ignored {
		if multiple {
			return batch.Result{Title: "Skipped: outside ignore rules", Unchanged: true}, nil
		}
		return none, errors.New("Outside the ignore rules. Check the project’s ignore patterns before reconnecting.")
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
			if errors.Is(err, filesystem.ErrDifferent) {
				return none, errors.New(output.DifferentVersions(output.Arg(output.ScopedPath(p.Scope, key)), store))
			}
			return none, err
		}
	case local.Mode()&os.ModeSymlink != 0:
		owner, err := p.LinkedStore(key)
		if err != nil {
			return none, err
		}
		if owner != store {
			return none, errors.New("The link points elsewhere. Check its target before moving it aside.")
		}
	default:
		return none, errors.New("A working entry already occupies the destination.")
	}
	return batch.Result{Title: "Reattached to " + store}, p.Storage.MarkDetached(key, false, "")
}
