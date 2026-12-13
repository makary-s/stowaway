package add

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func (a addPlan) publish(p *worktree.Tree, store string) error {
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

func (a addPlan) apply(p *worktree.Tree, store string, replaced map[string]bool) error {
	current, err := inspectAdd(p, store, a.key)
	if err != nil {
		return err
	}
	if current != a {
		return fmt.Errorf("add plan changed during execution: %s, run add again", a.work)
	}
	if err = current.checkChain(replaced); err != nil {
		return err
	}
	switch a.action {
	case "linked":
	case "preserve":
		err = a.connect()
	default:
		err = a.publish(p, store)
	}
	if err != nil {
		return err
	}
	if err = p.Storage.MarkRemoved(store, a.key, false); err != nil {
		return err
	}
	return p.Storage.MarkDetached(a.key, false, "")
}
