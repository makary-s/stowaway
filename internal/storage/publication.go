package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"stowaway/internal/filesystem"
)

// WithStage keeps temporary data out of all projects and their inventories.
func (p *Catalog) WithStage(use func(string) (bool, error)) error {
	if err := exactDirectories(p.directory, p.meta, true); err != nil {
		return err
	}
	return filesystem.WithTreeStage(filepath.Join(p.meta, "stage"), use)
}

// PublishEntry makes the payload and its parent visible in one rename.
// Even a stale worktree link cannot populate the slot while we are copying.
func (p *Catalog) PublishEntry(store, key, work string, build func(string) error, connect func() error) error {
	slot, err := p.slot(store, key, true)
	if err != nil {
		return err
	}
	defer delete(p.entryIndex, store)
	root := p.projectRoot(p.ids[store])
	payload := entryContent(root, key)
	return p.WithStage(func(stage string) (bool, error) {
		if err := os.Mkdir(stage, 0700); err != nil {
			return true, err
		}
		if err := build(filepath.Join(stage, filepath.Base(key))); err != nil {
			return true, err
		}
		if e, err := readEntry(stage, key); err != nil || e.redirect {
			return true, errors.Join(err, fmt.Errorf("invalid staged entry for %s", key))
		}
		var policy filesystem.PathPolicy
		version, err := policy.TreeVersion(stage, false)
		if err != nil {
			return true, err
		}
		original, err := os.Lstat(stage)
		if err != nil {
			return true, err
		}
		if err := moveSlot(p.directory, stage, slot); err != nil {
			return true, err
		}
		if connect != nil {
			err = connect()
		}
		if err == nil || filesystem.TreeCommitted(err) || filesystem.PointsTo(work, payload) {
			return true, errors.Join(err, clearForgotten(root, key))
		}
		if rollback := moveSlot(p.directory, slot, stage); rollback != nil {
			return false, errors.Join(err, rollback)
		}
		info, statErr := os.Lstat(stage)
		current, checkErr := policy.TreeVersion(stage, false)
		if statErr == nil && os.SameFile(info, original) && checkErr == nil && current == version {
			return true, err
		}
		return false, errors.Join(err, restoreSlot(p.directory, stage, slot))
	})
}

func restoreSlot(base, stage, slot string) error {
	if err := moveSlot(base, stage, slot); err != nil {
		return fmt.Errorf("changed entry retained at %s: %w", stage, err)
	}
	return fmt.Errorf("changed entry restored at %s", slot)
}

// Move the entire slot out of the public tree before validating what was
// actually displaced. Never recursively delete a structural directory.
func (p *Catalog) removeSlot(root, key string, check func(string) error) error {
	slot := entrySlot(root, key)
	before, err := os.Lstat(slot)
	if err != nil {
		return err
	}
	if !before.IsDir() {
		return fmt.Errorf("invalid shared slot %s", slot)
	}
	p.entryIndex = nil
	err = p.WithStage(func(stage string) (bool, error) {
		if err := moveSlot(p.directory, slot, stage); err != nil {
			return false, err
		}
		info, err := os.Lstat(stage)
		if err == nil && !os.SameFile(info, before) {
			err = fmt.Errorf("changed shared slot %s", slot)
		}
		if err == nil {
			_, err = readEntry(stage, key)
		}
		if err == nil {
			err = check(filepath.Join(stage, filepath.Base(key)))
		}
		if err != nil {
			return false, errors.Join(err, restoreSlot(p.directory, stage, slot))
		}
		return true, nil
	})
	if err != nil {
		return err
	}
	for dir := filepath.Dir(slot); dir != entriesRoot(root); dir = filepath.Dir(dir) {
		parent, err := openDirectories(p.directory, filepath.Dir(dir), false)
		if err != nil {
			return err
		}
		err = unix.Unlinkat(int(parent.Fd()), filepath.Base(dir), unix.AT_REMOVEDIR)
		parent.Close()
		if errors.Is(err, unix.ENOTEMPTY) || errors.Is(err, unix.EEXIST) {
			break
		}
		if err != nil {
			return err
		}
	}
	return nil
}
