package sync

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, _ []string, opts execution.Options, stop func() bool) (int, error) {
	store, err := batch.Store(p, opts.Storage, true)
	if err != nil {
		return 2, err
	}
	keys, err := p.Storage.Keys(store)
	if err != nil {
		return 2, err
	}
	return batch.Run(p, "sync", keys, false, stop, func(key string) (batch.Result, error) {
		return update(p, key, store, opts.Mode == "force")
	})
}

func update(p *worktree.Tree, key, store string, force bool) (batch.Result, error) {
	var none batch.Result
	if p.Storage.Removed(store, key) {
		return batch.Result{Title: "Skipped: excluded from sync", Unchanged: true}, nil
	}
	if p.Storage.Detached(key) {
		return batch.Result{Title: "Skipped: detached in this working copy", Hint: "For reconnection options, see\nstowaway attach --help", Unchanged: true}, nil
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return none, err
	}
	if !ignored {
		return batch.Result{Title: "Skipped: outside ignore rules — check the project’s ignore patterns", Unchanged: true}, nil
	}

	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	if err := filesystem.RequireFile(snap); err != nil {
		return none, err
	}
	work, err := filesystem.CheckedPath(p.Root, key, true)
	if err != nil {
		return none, err
	}
	local, err := filesystem.Entry(work)
	if err != nil {
		return none, err
	}
	if local == nil {
		return batch.Result{Title: "Linked to " + store}, os.Symlink(snap, work)
	}
	isLink := local.Mode()&os.ModeSymlink != 0
	if isLink {
		owner, err := p.LinkedStore(key)
		if err != nil {
			return none, err
		}
		if owner == store {
			return batch.Result{Title: "Already linked to " + store, Unchanged: true}, nil
		}
		if owner != "" {
			return none, fmt.Errorf("Already linked to %s. For switching options, see\nstowaway storage switch --help", owner)
		}
		target, err := os.Stat(work)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
			return none, errors.New("Broken symlink. Repair the target or move the link aside, then retry.")
		}
		if err != nil {
			return none, err
		}
		if !target.Mode().IsRegular() {
			return none, errors.New("Symlink target is not a regular file.")
		}
		if !force {
			return none, fmt.Errorf("External symlink. Check its target first. %s redirects the link to %s and leaves the target intact.", output.ErrorCode("--force"), store)
		}
	} else {
		if !local.Mode().IsRegular() {
			return none, errors.New("Expected a regular working file or a link to one.")
		}
		if !force {
			command := "stowaway sync"
			if store != p.Storage.DefaultStore() && !strings.HasPrefix(store, "-") {
				command += " -s " + output.Arg(store)
			}
			return none, fmt.Errorf("Local file kept. Compare it with the shared file in %s:\n%s\nTo restore it, move the local file aside and run\n%s\nWarning: %s can discard local edits throughout this directory.", store, output.ShortPath(snap), command, output.ErrorCode("sync --force"))
		}
	}
	err = filesystem.InstallLink(work, snap, func(path string) bool {
		displaced, err := os.Lstat(path)
		return err == nil && os.SameFile(local, displaced) && local.Mode() == displaced.Mode() && local.Size() == displaced.Size() && local.ModTime().Equal(displaced.ModTime())
	})
	if err != nil {
		return none, err
	}
	if isLink {
		return batch.Result{Title: "Redirected external links to " + store}, nil
	}
	return batch.Result{Title: "Replaced local files with links to " + store}, nil
}
