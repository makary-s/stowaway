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

func (a plan) publish(p *worktree.Tree, store, expected string) error {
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
	defer os.Remove(staged)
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
	backup := filepath.Join(dir, "previous")
	overwrite := a.action == "overwrite"
	if overwrite {
		if err = filesystem.RequireFile(a.snap); err != nil {
			return err
		}
		if err = os.Link(a.snap, backup); err != nil {
			return err
		}
		if err = a.checkVersion(expected, staged, backup); err != nil {
			os.Remove(backup)
			return err
		}
		if err = os.Rename(staged, a.snap); err != nil {
			os.Remove(backup)
			return err
		}
	} else if err = os.Link(staged, a.snap); err != nil {
		return err
	}
	if err = a.connect(); err != nil && !filesystem.PointsTo(a.work, a.snap) {
		// A different working copy may have edited the new snapshot during installation.
		current, e := os.Lstat(a.snap)
		if e != nil || !os.SameFile(current, published) || current.Size() != published.Size() || !current.ModTime().Equal(published.ModTime()) {
			if overwrite {
				return fmt.Errorf("%w, previous snapshot retained at %s", err, backup)
			}
			return err
		}
		if overwrite {
			return errors.Join(err, os.Rename(backup, a.snap))
		}
		return errors.Join(err, os.Remove(a.snap))
	}
	if overwrite {
		err = errors.Join(err, os.Remove(backup))
	}
	return err
}

func (a plan) apply(p *worktree.Tree, store string, replaced map[string]bool, expected string) error {
	current, err := inspect(p, store, a.key, execution.Options{ReplaceSymlinks: a.link != ""})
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
