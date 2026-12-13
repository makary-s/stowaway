package sync

import (
	"errors"
	"os"
	"syscall"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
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
	retryStore := opts.Storage
	if retryStore == "" && store != p.Storage.DefaultStore() {
		retryStore = store
	}
	return batch.Run(p.Scope, "sync", keys, false, stop, func(key string) (result, error) {
		return update(p, key, store, opts.Mode == "force")
	}, describe, failureText(store, retryStore))
}

type localConflict string

func (snapshot localConflict) Error() string { return "local file conflicts with " + string(snapshot) }

type otherStore string

func (owner otherStore) Error() string { return "already linked to " + string(owner) }

var (
	errExternalLink = errors.New("external symlink")
	errBrokenLink   = errors.New("broken symlink")
)

type action uint8

const (
	excluded action = iota + 1
	detached
	outsideIgnore
	linked
	alreadyLinked
	redirected
	replaced
)

type result struct {
	action action
	store  string
}

func update(p *worktree.Tree, key, store string, force bool) (result, error) {
	var none result
	if p.Storage.Removed(store, key) {
		return result{action: excluded}, nil
	}
	if p.Storage.Detached(key) {
		return result{action: detached}, nil
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return none, err
	}
	if !ignored {
		return result{action: outsideIgnore}, nil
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
		return result{action: linked, store: store}, os.Symlink(snap, work)
	}
	isLink := local.Mode()&os.ModeSymlink != 0
	if isLink {
		owner, err := p.LinkedStore(key)
		if err != nil {
			return none, err
		}
		if owner == store {
			return result{action: alreadyLinked, store: store}, nil
		}
		if owner != "" {
			return none, otherStore(owner)
		}
		target, err := os.Stat(work)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
			return none, errBrokenLink
		}
		if err != nil {
			return none, err
		}
		if !target.Mode().IsRegular() {
			return none, errors.New("Symlink target is not a regular file.")
		}
		if !force {
			return none, errExternalLink
		}
	} else {
		if !local.Mode().IsRegular() {
			return none, errors.New("Expected a regular working file or a link to one.")
		}
		if !force {
			return none, localConflict(snap)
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
		return result{action: redirected, store: store}, nil
	}
	return result{action: replaced, store: store}, nil
}
