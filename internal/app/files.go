package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

func fileStore(p *project, command, selected string) (string, error) {
	connected, err := p.connected()
	if err != nil {
		return "", err
	}
	if len(connected) > 1 && (selected == "" || (command != "remove" && command != "apply")) {
		return "", fmt.Errorf("Multiple storages in this subtree: %s. Run from a narrower directory or use stowaway storage switch <name> --force.", strings.Join(connected, ", "))
	}
	if selected != "" && len(connected) > 0 && (command == "sync" || command == "add") && connected[0] != selected {
		return "", fmt.Errorf("Current links use %s. To use %s, run stowaway storage switch %s first.", connected[0], selected, selected)
	}
	if selected == "" {
		selected = p.defaultStore()
		if len(connected) > 0 {
			selected = connected[0]
		}
	}
	_, err = p.storeDir(selected)
	return selected, err
}

type fileResult struct {
	title     string
	unchanged bool
}

func fileCommand(p *project, command, key, selected, mode string, stop func() bool) (int, error) {
	var store string
	var err error
	switch command {
	case "attach", "detach":
		// Each candidate supplies its own store, even in a mixed subtree.
	case "sync", "remove", "apply", "prune":
		if command == "prune" && mode != "dangerous" && mode != "dry-run" {
			return 2, errors.New("Choose exactly one of --dry-run or --dangerous.")
		}
		if key == "" && (command == "remove" || command == "apply") {
			return 2, errors.New("Expected a file path.")
		}
		store, err = fileStore(p, command, selected)
		if err != nil {
			return 2, err
		}
	default:
		return 2, fmt.Errorf("Unknown file operation: %s", command)
	}
	var keys []string
	switch {
	case key != "":
		keys = []string{key}
	case command == "detach":
		keys, err = p.allKeys()
	case command == "attach":
		keys, err = p.listDetached()
	default:
		keys, err = p.keys(store)
	}
	if err != nil {
		return 2, err
	}

	groups := map[fileResult][]string{}
	var order []fileResult
	var problems []string
	for _, candidate := range keys {
		if stop() {
			break
		}
		display := scopedPath(p.scope, candidate)
		result, err := updateOne(p, command, store, candidate, mode, key == "")
		if err != nil {
			message := strings.TrimSuffix(err.Error(), ": "+filepath.Join(p.root, candidate))
			message = strings.TrimSuffix(message, ": "+candidate)
			problems = append(problems, display+": "+message)
			continue
		}
		if result.title == "" {
			continue
		}
		if _, ok := groups[result]; !ok {
			order = append(order, result)
		}
		groups[result] = append(groups[result], display)
	}
	printGroup("Failed to "+command, problems, true)
	for _, result := range order {
		marker := successMarker
		if result.unchanged {
			marker = neutralMarker
		}
		writeGroup(os.Stdout, result.title, groups[result], marker)
	}
	if stop() {
		warn("Interrupted during " + command + ".")
		return 0, nil
	}
	if len(problems) > 0 {
		if key != "" {
			return 2, nil
		}
		return 1, nil
	}
	if len(groups) == 0 {
		say("Nothing to " + command + " in this directory.")
	}
	return 0, nil
}

func updateOne(p *project, command, store, key, mode string, batch bool) (fileResult, error) {
	var none fileResult
	switch command {
	case "sync":
		return syncPath(p, store, key, mode == "force")
	case "prune":
		if !p.removed(store, key) {
			return none, nil
		}
	case "detach":
		owner, err := p.linkedStore(key)
		if err != nil {
			return none, err
		}
		if owner == "" {
			if batch {
				return none, nil
			}
			return none, errors.New("Expected a managed link.")
		}
		store = owner
	case "attach":
		store = p.detachedStore(key)
		if store == "" {
			if batch {
				return none, nil
			}
			return none, errors.New("Expected a detached file.")
		}
		if p.removed(store, key) {
			return none, fmt.Errorf("Excluded from sync in %s.", store)
		}
		ignored, err := p.ignored(key)
		if err != nil {
			return none, err
		}
		if !ignored {
			if batch {
				return fileResult{"Skipped: outside ignore rules", true}, nil
			}
			return none, errors.New("Outside the ignore rules.")
		}
	}
	snap, err := snapshotPath(p, store, key, false)
	if err != nil {
		return none, err
	}
	if command == "remove" {
		if err := requireFile(snap); err != nil {
			return none, err
		}
		if p.removed(store, key) {
			return fileResult{"Already excluded from sync in " + store, true}, nil
		}
		return fileResult{title: "Excluded from sync in " + store + " — snapshot kept"}, p.markRemoved(store, key, true)
	}
	work, err := checkedPath(p.root, key, false)
	if err != nil {
		return none, err
	}
	local, err := entry(work)
	if err != nil {
		return none, err
	}
	if command == "prune" {
		info, err := entry(snap)
		if err != nil {
			return none, err
		}
		if info == nil {
			// A previous prune may have stopped between unlink and saving the metadata.
			if mode == "dry-run" {
				return fileResult{"Would clear records for missing snapshots in " + store, true}, nil
			}
			return fileResult{title: "Cleared records for missing snapshots in " + store}, p.finishPrune(store, key)
		}
	}
	if err := requireFile(snap); err != nil {
		return none, err
	}
	switch command {
	case "prune":
		if local != nil && !local.Mode().IsRegular() {
			owner, err := p.linkedStore(key)
			if err != nil {
				return none, err
			}
			if owner == store {
				return fileResult{"Kept: still linked in this working copy", true}, nil
			}
			return none, fmt.Errorf("Unexpected entry at removed path: %s", key)
		}
		if mode == "dry-run" {
			return fileResult{"Would delete snapshots from " + store, true}, nil
		}
		if err := unix.Unlink(snap); err != nil {
			return none, err
		}
		return fileResult{title: "Deleted snapshots from " + store}, p.finishPrune(store, key)
	case "detach":
		previous, err := os.Readlink(work)
		if err != nil {
			return none, err
		}
		owner, err := p.linkedStore(key)
		if err != nil {
			return none, err
		}
		if owner != store {
			return none, fmt.Errorf("Link target changed: %s", key)
		}
		if err := p.markDetached(key, true, store); err != nil {
			return none, err
		}
		if err := materialize(snap, work, previous); err != nil {
			if current, e := os.Readlink(work); e == nil && current == previous {
				return none, errors.Join(err, p.markDetached(key, false, ""))
			}
			return none, err
		}
		return fileResult{title: "Detached from " + store + " — local copies kept"}, nil
	case "apply":
		if local != nil {
			if local.Mode()&os.ModeSymlink != 0 {
				return none, errors.New("Cannot apply a snapshot over a symlink.")
			}
			if !local.Mode().IsRegular() {
				return none, errors.New("Expected an ordinary working file.")
			}
			same, err := identical(work, snap)
			if err != nil {
				return none, err
			}
			if !same {
				return none, fmt.Errorf("Working file differs from the snapshot in %s.", store)
			}
			return fileResult{"Already matches the snapshot in " + store, true}, nil
		}
		if _, err := checkedPath(p.root, key, true); err != nil {
			return none, err
		}
		return fileResult{title: "Applied snapshots from " + store + " as local files"}, materialize(snap, work, "")
	case "attach":
		switch {
		case local == nil:
			if _, err := checkedPath(p.root, key, true); err != nil {
				return none, err
			}
			if err := os.Symlink(snap, work); err != nil {
				return none, err
			}
		case local.Mode().IsRegular():
			if err := connectFile(work, snap); err != nil {
				return none, err
			}
		case local.Mode()&os.ModeSymlink != 0:
			owner, err := p.linkedStore(key)
			if err != nil {
				return none, err
			}
			if owner != store {
				return none, errors.New("The existing link points elsewhere.")
			}
		default:
			return none, errors.New("A working entry already occupies the destination.")
		}
		return fileResult{title: "Reattached to " + store}, p.markDetached(key, false, "")
	default:
		return none, fmt.Errorf("Unknown file operation: %s", command)
	}
}

func syncPath(p *project, store, key string, force bool) (fileResult, error) {
	var none fileResult
	if p.removed(store, key) {
		return fileResult{"Skipped: excluded from sync", true}, nil
	}
	if p.detached(key) {
		return fileResult{"Skipped: detached in this working copy", true}, nil
	}
	ignored, err := p.ignored(key)
	if err != nil {
		return none, err
	}
	if !ignored {
		return fileResult{"Skipped: outside ignore rules", true}, nil
	}

	snap, err := snapshotPath(p, store, key, false)
	if err != nil {
		return none, err
	}
	if err := requireFile(snap); err != nil {
		return none, err
	}
	work, err := checkedPath(p.root, key, true)
	if err != nil {
		return none, err
	}
	local, err := entry(work)
	if err != nil {
		return none, err
	}
	if local == nil {
		return fileResult{title: "Linked to " + store}, os.Symlink(snap, work)
	}
	isLink := local.Mode()&os.ModeSymlink != 0
	if isLink {
		owner, err := p.linkedStore(key)
		if err != nil {
			return none, err
		}
		if owner == store {
			return fileResult{"Already linked to " + store, true}, nil
		}
		if owner != "" {
			return none, fmt.Errorf("Already linked to %s. Use stowaway storage switch.", owner)
		}
		target, err := os.Stat(work)
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.ELOOP) {
			return none, errors.New("Broken symlink.")
		}
		if err != nil {
			return none, err
		}
		if !target.Mode().IsRegular() {
			return none, errors.New("Symlink target is not a regular file.")
		}
		if !force {
			return none, fmt.Errorf("External symlink. --force will redirect it to %s.", store)
		}
	} else {
		if !local.Mode().IsRegular() {
			return none, errors.New("Expected a regular working file or a link to one.")
		}
		if !force {
			return none, fmt.Errorf("Local file. --force will replace it with a link to %s.", store)
		}
	}
	err = installLink(work, snap, func(path string) bool {
		displaced, err := os.Lstat(path)
		return err == nil && os.SameFile(local, displaced) && local.Mode() == displaced.Mode() && local.Size() == displaced.Size() && local.ModTime().Equal(displaced.ModTime())
	})
	if err != nil {
		return none, err
	}
	if isLink {
		return fileResult{title: "Redirected external links to " + store}, nil
	}
	return fileResult{title: "Replaced local files with links to " + store}, nil
}
