package link

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func (a plan) publish(p *worktree.Tree, store, expected string) (err error) {
	if _, err := p.Storage.SnapshotPath(store, a.key, true); err != nil {
		return err
	}
	root, err := p.Storage.StoreDir(store)
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, ".stowaway-copy-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	staged := filepath.Join(dir, "snapshot")
	discard := true
	defer func() {
		if discard {
			if cleanup := os.Remove(staged); cleanup != nil && !os.IsNotExist(cleanup) {
				err = errors.Join(err, cleanup)
			}
		}
	}()
	if err = filesystem.CopyNew(a.source, staged); err != nil {
		return err
	}
	if !a.matches(a.work, staged) {
		return fmt.Errorf("working path changed: %s", a.work)
	}
	published, err := os.Lstat(staged)
	if err != nil {
		return err
	}
	if a.action == "overwrite" {
		previous, err := os.Lstat(a.snap)
		if err != nil {
			return err
		}
		if !previous.Mode().IsRegular() {
			return execution.ErrStale
		}
		if err := a.checkVersion(expected, staged, a.snap); err != nil {
			return err
		}
		discard, err = a.swapSnapshot(staged, expected, previous, published)
		return err
	}
	if err = os.Link(staged, a.snap); err != nil {
		return err
	}
	if err = a.connect(); err != nil && !filesystem.PointsTo(a.work, a.snap) && unchanged(a.snap, published) {
		return errors.Join(err, os.Remove(a.snap))
	}
	return err
}

func unchanged(path string, before os.FileInfo) bool {
	current, err := os.Lstat(path)
	return err == nil && os.SameFile(current, before) && current.Mode() == before.Mode() &&
		current.Size() == before.Size() && current.ModTime().Equal(before.ModTime())
}

// An editor can replace the snapshot between the last check and the exchange.
// Only discard the entry actually displaced if we can account for its contents.
func (a plan) swapSnapshot(staged, expected string, previous, published os.FileInfo) (discard bool, err error) {
	if err := filesystem.Exchange(staged, a.snap); err != nil {
		return true, fmt.Errorf("cannot replace %s safely: %w", a.snap, err)
	}
	if !unchanged(staged, previous) {
		err = execution.ErrStale
	} else {
		err = a.checkVersion(expected, a.snap, staged)
	}
	if err == nil {
		err = a.connect()
		if err == nil || filesystem.PointsTo(a.work, a.snap) {
			if !unchanged(staged, previous) {
				return false, errors.Join(err, fmt.Errorf("previous snapshot changed and was retained at %s", staged))
			}
			return true, err
		}
	}
	// A second save can race with rollback, even without a visible mtime change.
	if unchanged(a.snap, published) && filesystem.Exchange(a.snap, staged) == nil {
		if unchanged(staged, published) && a.matches(a.work, staged) {
			return true, err
		}
	}
	return false, fmt.Errorf("%w Check %s and the retained entry at %s", err, a.snap, staged)
}

func (a plan) apply(p *worktree.Tree, store string, replaced map[string]bool, expected string) error {
	current, err := inspect(p, store, a.key, execution.Options{Mode: a.fileDirection, Force: a.ignoreBypassed, ReplaceSymlinks: a.link != ""})
	if err != nil {
		return err
	}
	if current != a {
		return fmt.Errorf("File changed during linking: %s. Inspect it with stowaway status.", a.work)
	}
	if err = current.checkChain(replaced); err != nil {
		return err
	}
	switch a.action {
	case "restore":
		if _, err = filesystem.CheckedPath(p.Root, a.key, true); err == nil {
			err = os.Symlink(a.snap, a.work)
		}
	case "linked":
	case "preserve":
		if err = a.checkVersion(expected, a.source, a.snap); err == nil {
			err = a.connect()
		}
	default:
		err = a.publish(p, store, expected)
	}
	return err
}
