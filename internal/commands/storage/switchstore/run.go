package switchstore

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

type switchPath struct {
	path, previous, next, display string
}

func prepareSwitch(p *worktree.Tree, key, target, targetRoot, current string) (switchPath, error) {
	next := filepath.Join(targetRoot, p.Project, key)
	if err := filesystem.CheckDirectories(p.Directory, filepath.Dir(next)); err != nil {
		return switchPath{}, err
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return switchPath{}, err
	}
	if !ignored {
		return switchPath{}, errors.New("not ignored here. Check the project’s ignore rules")
	}
	if p.Storage.Removed(target, key) {
		return switchPath{}, errors.New("removed from this store. Choose a store that still shares it")
	}
	snapshot, err := filesystem.Entry(next)
	if err != nil {
		return switchPath{}, err
	}
	if snapshot == nil {
		return switchPath{}, errors.New("missing in this store. Share it there first or choose another store")
	}
	if !snapshot.Mode().IsRegular() {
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
	return switchPath{path, previous, next, output.ScopedPath(p.Scope, key)}, nil
}

func run(p *worktree.Tree, target string, force bool, stop func() bool) (int, error) {
	root, err := p.Storage.StoreDir(target)
	if err != nil {
		return 2, err
	}
	keys, err := p.Storage.AllKeys()
	if err != nil {
		return 2, err
	}
	stores := map[string]bool{}
	var updates []switchPath
	var blockers, paths []string
	for _, key := range keys {
		if stop() {
			output.Warn("Interrupted before switching links.")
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
			item, err = prepareSwitch(p, key, target, root, current)
			if err == nil {
				updates = append(updates, item)
				paths = append(paths, item.display)
				continue
			}
		}
		blockers = append(blockers, output.ScopedPath(p.Scope, key)+": "+err.Error())
	}
	if stop() {
		output.Warn("Interrupted before switching links.")
		return 2, nil
	}
	if len(blockers) > 0 {
		output.Warn("Cannot switch to " + target + ". No links changed.")
		output.PrintGroup("Blocked paths", blockers, true)
		return 2, nil
	}
	if len(stores) > 1 && !force {
		output.Warn("Links here use different stores: " + strings.Join(slices.Sorted(maps.Keys(stores)), ", "))
		output.PrintGroup("Would switch to "+target, paths, true)
		output.Warn("To redirect all listed links, run\nstowaway storage switch --force " + output.Arg(target))
		return 2, nil
	}
	if len(updates) == 0 {
		if len(stores) > 0 {
			output.Say("All links already use " + target + ".")
		} else if target == p.Storage.DefaultStore() {
			output.Say("No links to switch. Default storage: " + target)
		} else {
			if strings.HasPrefix(target, "-") {
				return 2, errors.New("No links to switch. Rename this store without a leading dash before using it with sync -s.")
			}
			return 2, fmt.Errorf("No links to switch. To restore shared files here, run\nstowaway sync -s %s", output.Arg(target))
		}
		return 0, nil
	}

	for i, item := range updates {
		if stop() {
			return rollbackSwitch(p, updates[:i], nil)
		}
		if err := replaceStoreLink(p, item.path, item.previous, item.next); err != nil {
			return rollbackSwitch(p, updates[:i], fmt.Errorf("%s: %w", item.display, err))
		}
	}
	if stop() {
		return rollbackSwitch(p, updates, nil)
	}
	output.PrintGroup("Switched to "+target, paths, false)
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
	var failures []string
	for _, item := range slices.Backward(applied) {
		if err := replaceStoreLink(p, item.path, item.next, item.previous); err != nil {
			failures = append(failures, item.display+": "+err.Error())
		}
	}
	if len(failures) > 0 {
		if cause != nil {
			output.Warn("Switch interrupted: " + cause.Error())
		} else {
			output.Warn("Switch interrupted.")
		}
		output.PrintGroup("Could not restore", failures, true)
		output.Warn("To inspect these paths, run\nstowaway status")
		return 2, nil
	}
	if cause == nil {
		output.Warn(fmt.Sprintf("Switch interrupted. Restored %d links.", len(applied)))
	}
	return 2, cause
}
