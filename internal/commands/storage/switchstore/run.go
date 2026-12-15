package switchstore

import (
	"errors"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

var (
	errNotIgnored = errors.New("not ignored here")
	errMerged     = errors.New("file now belongs to a shared directory")
	errMissing    = errors.New("missing in this store")
)

type switchProblem struct {
	key string
	err error
}

type switchPath struct {
	path, previous, next, key string
}

func prepareSwitch(p *worktree.Tree, key, target, current string) (switchPath, error) {
	if err := p.Paths.Check(key); err != nil {
		return switchPath{}, err
	}
	if parent, err := p.Storage.DirectoryOwner(key); err != nil {
		return switchPath{}, err
	} else if parent != "" {
		return switchPath{}, errMerged
	}
	next, err := p.Storage.SnapshotPath(target, key, false)
	if err != nil {
		return switchPath{}, err
	}
	if err := filesystem.CheckDirectories(p.Directory, filepath.Dir(next)); err != nil {
		return switchPath{}, err
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return switchPath{}, err
	}
	if !ignored {
		return switchPath{}, errNotIgnored
	}
	snapshot, err := filesystem.Entry(next)
	if err != nil {
		return switchPath{}, err
	}
	if snapshot == nil {
		return switchPath{}, errMissing
	}
	dir, err := p.Storage.IsDirectory(target, key)
	if err != nil {
		return switchPath{}, err
	}
	oldDir, err := p.Storage.IsDirectory(current, key)
	if err != nil {
		return switchPath{}, err
	}
	if dir != oldDir {
		return switchPath{}, errors.New("source and target have different types")
	}
	if dir {
		if _, err := p.Paths.TreeVersion(next, false); err != nil {
			return switchPath{}, err
		}
		if err := p.CheckDirectory(key); err != nil {
			return switchPath{}, err
		}
	} else if err := p.CheckFile(key); err != nil {
		return switchPath{}, err
	}
	if !dir && !snapshot.Mode().IsRegular() {
		return switchPath{}, errors.New("target snapshot is not a regular file")
	}
	path := filepath.Join(p.Root, key)
	previous, err := os.Readlink(path)
	if err != nil {
		return switchPath{}, err
	}
	// A concurrent edit must not turn a previously managed link into an external one.
	owner, err := p.LinkedStore(key)
	if err != nil {
		return switchPath{}, err
	}
	if owner != current {
		return switchPath{}, errors.New("working link changed during switch")
	}
	return switchPath{path, previous, next, key}, nil
}

func run(p *worktree.Tree, target string, force bool, stop func() bool) (int, error) {
	_, err := p.Storage.StoreDir(target)
	if err != nil {
		return 2, err
	}
	keys, err := p.LinkKeys()
	if err != nil {
		return 2, err
	}
	stores := map[string]bool{}
	var updates []switchPath
	var blockers []switchProblem
	for _, key := range keys {
		if stop() {
			reportStopped()
			return 2, nil
		}
		current, err := p.LinkedStore(key)
		if err == nil {
			if current == "" {
				continue
			}
			stores[current] = true
			if current == target {
				continue
			}
			var item switchPath
			item, err = prepareSwitch(p, key, target, current)
			if err == nil {
				updates = append(updates, item)
				continue
			}
		}
		blockers = append(blockers, switchProblem{key, err})
	}
	if stop() {
		reportStopped()
		return 2, nil
	}
	if len(blockers) > 0 {
		reportBlocked(p.Scope, target, blockers)
		return 2, nil
	}
	if len(stores) > 1 && !force {
		reportMixed(p.Scope, target, stores, updates)
		return 2, nil
	}
	if len(updates) == 0 {
		if len(stores) == 0 && target != p.Storage.DefaultStore() {
			return 2, noLinksError(target)
		}
		reportUnchanged(target, len(stores) > 0)
		return 0, nil
	}

	for i, item := range updates {
		if stop() {
			return rollbackSwitch(p, updates[:i], nil)
		}
		if err := replaceStoreLink(p, item.path, item.previous, item.next); err != nil {
			return rollbackSwitch(p, updates[:i], pathError(p.Scope, item.key, err))
		}
	}
	if stop() {
		return rollbackSwitch(p, updates, nil)
	}
	reportSwitched(p.Scope, target, updates)
	return 0, nil
}

func replaceStoreLink(p *worktree.Tree, path, previous, next string) error {
	if err := filesystem.CheckDirectories(p.Root, filepath.Dir(path)); err != nil {
		return err
	}
	return filesystem.ReplaceLink(path, previous, next)
}

func rollbackSwitch(p *worktree.Tree, applied []switchPath, cause error) (int, error) {
	// Finish rollback after a cooperative stop. Restore only links this run still owns.
	var failures []switchProblem
	for _, item := range slices.Backward(applied) {
		if err := replaceStoreLink(p, item.path, item.next, item.previous); err != nil {
			failures = append(failures, switchProblem{item.key, err})
		}
	}
	reportRollback(p.Scope, cause, len(applied), failures)
	if len(failures) > 0 {
		return 2, nil
	}
	return 2, cause
}
