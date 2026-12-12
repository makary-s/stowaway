package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func storage(p *project, op string, args []string, force bool, stop func() bool) (int, error) {
	if stop() {
		warn("Interrupted before storage changes.")
		return 2, nil
	}
	name := args[0]
	switch op {
	case "create":
		if err := p.create(name, ""); err != nil {
			return 2, err
		}
		say("Created storage " + name + ".")
	case "clone":
		if name == "" {
			return 2, errors.New("Expected a source storage.")
		}
		if err := p.create(args[1], name); err != nil {
			return 2, err
		}
		say("Cloned storage " + name + " to " + args[1] + ".")
	case "rename":
		if err := p.rename(name, args[1]); err != nil {
			return 2, err
		}
		if name == args[1] {
			say("Storage is already named " + name + ".")
		} else {
			say("Renamed storage " + name + " to " + args[1] + ".")
		}
	case "set-default":
		previous := p.defaultStore()
		if err := p.setDefault(name); err != nil {
			return 2, err
		}
		if name == previous {
			say("Default storage is already " + name + ".")
		} else {
			say("Default storage: " + name + " (was " + previous + ")")
		}
	case "switch":
		return switchStore(p, name, force, stop)
	default:
		return 2, fmt.Errorf("Unknown storage command: %s", op)
	}
	return 0, nil
}

type switchPath struct {
	path, previous, next, display string
}

func (p *project) prepareSwitch(key, target, targetRoot, current string) (switchPath, error) {
	next := filepath.Join(targetRoot, p.project, key)
	if err := checkDirectories(p.directory, filepath.Dir(next)); err != nil {
		return switchPath{}, err
	}
	ignored, err := p.ignored(key)
	if err != nil {
		return switchPath{}, err
	}
	if !ignored {
		return switchPath{}, errors.New("outside the current ignore rules")
	}
	if p.removed(target, key) {
		return switchPath{}, errors.New("excluded from the target storage")
	}
	snapshot, err := entry(next)
	if err != nil {
		return switchPath{}, err
	}
	if snapshot == nil {
		return switchPath{}, errors.New("no snapshot in the target storage")
	}
	if !snapshot.Mode().IsRegular() {
		return switchPath{}, errors.New("target snapshot is not a regular file")
	}
	path := filepath.Join(p.root, key)
	previous, err := os.Readlink(path)
	if err != nil {
		return switchPath{}, err
	}
	// A concurrent edit must not turn a previously managed link into an external one.
	owner, err := p.linkedStore(key)
	if err != nil {
		return switchPath{}, err
	}
	if owner != current {
		return switchPath{}, errors.New("working link changed during switch")
	}
	return switchPath{path, previous, next, scopedPath(p.scope, key)}, nil
}

func switchStore(p *project, target string, force bool, stop func() bool) (int, error) {
	root, err := p.storeDir(target)
	if err != nil {
		return 2, err
	}
	keys, err := p.allKeys()
	if err != nil {
		return 2, err
	}
	stores := map[string]bool{}
	var updates []switchPath
	var blockers, paths []string
	for _, key := range keys {
		if stop() {
			warn("Interrupted before switching links.")
			return 2, nil
		}
		current, err := p.linkedStore(key)
		if err == nil {
			if current == "" {
				continue
			}
			stores[current] = true
			if current == target {
				continue
			}
			var item switchPath
			item, err = p.prepareSwitch(key, target, root, current)
			if err == nil {
				updates = append(updates, item)
				paths = append(paths, item.display)
				continue
			}
		}
		blockers = append(blockers, scopedPath(p.scope, key)+": "+err.Error())
	}
	if stop() {
		warn("Interrupted before switching links.")
		return 2, nil
	}
	if len(blockers) > 0 {
		warn("Cannot switch to " + target + ".")
		printGroup("Blocked paths", blockers, true)
		return 2, nil
	}
	if len(stores) > 1 && !force {
		warn("Links in this directory use multiple storages: " + strings.Join(slices.Sorted(maps.Keys(stores)), ", "))
		printGroup("Would switch to "+target, paths, true)
		warn("Run stowaway storage switch " + target + " --force to switch these links.")
		return 2, nil
	}
	if len(updates) == 0 {
		if len(stores) > 0 {
			say("All links already use " + target + ".")
		} else if target == p.defaultStore() {
			say("No links to switch. Default storage: " + target)
		} else {
			return 2, fmt.Errorf("No links to switch. To connect this directory, run stowaway sync -s %s", target)
		}
		return 0, nil
	}

	for i, item := range updates {
		if stop() {
			return rollbackSwitch(p, updates[:i], nil)
		}
		if err := p.replaceStoreLink(item.path, item.previous, item.next); err != nil {
			return rollbackSwitch(p, updates[:i], fmt.Errorf("%s: %w", item.display, err))
		}
	}
	if stop() {
		return rollbackSwitch(p, updates, nil)
	}
	printGroup("Switched to "+target, paths, false)
	return 0, nil
}

func (p *project) replaceStoreLink(path, previous, next string) error {
	if err := checkDirectories(p.root, filepath.Dir(path)); err != nil {
		return err
	}
	return replaceLink(path, previous, next)
}

func rollbackSwitch(p *project, applied []switchPath, cause error) (int, error) {
	// Finish rollback after a cooperative stop. Restore only links this run still owns.
	var failures []string
	for _, item := range slices.Backward(applied) {
		if err := p.replaceStoreLink(item.path, item.next, item.previous); err != nil {
			failures = append(failures, item.display+": "+err.Error())
		}
	}
	if len(failures) > 0 {
		if cause != nil {
			warn("Switch interrupted: " + cause.Error())
		} else {
			warn("Switch interrupted.")
		}
		printGroup("Could not restore", failures, true)
		warn("Run stowaway status to inspect these paths.")
		return 2, nil
	}
	if cause == nil {
		warn(fmt.Sprintf("Switch interrupted. Restored %d links.", len(applied)))
	}
	return 2, cause
}
