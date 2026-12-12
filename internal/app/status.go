package app

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

func projectPath(root, arg string) (string, error) {
	if arg == "" {
		return "", errors.New("Expected a file path.")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", err
	}
	path := filepath.Clean(arg)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	local, err := filepath.Rel(cwd, path)
	if err != nil || local == "." || !filepath.IsLocal(local) {
		return "", errors.New("Expected a file in the current subtree.")
	}
	key, err := filepath.Rel(root, path)
	if err != nil || key == "." || !filepath.IsLocal(key) {
		return "", errors.New("Expected a file inside the project.")
	}
	return key, nil
}

func workingKind(root, path, store string) (string, error) {
	if err := checkDirectories(root, filepath.Dir(path)); err != nil {
		return "", err
	}
	if store != "" {
		return "linked to " + store, nil
	}
	info, err := entry(path)
	if err != nil {
		return "", err
	}
	switch {
	case info == nil:
		return "missing", nil
	case info.Mode().IsRegular():
		return "file", nil
	case info.IsDir():
		return "directory", nil
	case info.Mode()&os.ModeSymlink == 0:
		return "special file", nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return "broken symlink", nil
		}
		return "", err
	}
	return "external symlink", nil
}

// A directory inherits the closest unambiguous store. Mixed ancestors
// must not contribute missing snapshots to an unrelated subtree.
type directoryStores map[string]string

func (sources directoryStores) record(dir, store string) {
	for ; ; dir = filepath.Dir(dir) {
		previous, ok := sources[dir]
		if ok {
			if previous == store || previous == "" {
				return
			}
			sources[dir] = ""
		} else {
			sources[dir] = store
		}
		if dir == "." {
			return
		}
	}
}

func (sources directoryStores) expected(key string) string {
	for dir := filepath.Dir(key); ; dir = filepath.Dir(dir) {
		if store, ok := sources[dir]; ok || dir == "." {
			return store
		}
	}
}

func status(p *project, requested string, quiet bool) (int, error) {
	visible, err := p.connected()
	if err != nil {
		return 2, err
	}
	useDefault := len(visible) == 0
	if useDefault {
		visible = []string{p.defaultStore()}
	}
	paths := map[string]bool{}
	sources := directoryStores{}
	snapshots := map[string]map[string]bool{}
	locations := map[string][]string{}
	for _, store := range visible {
		dirs := map[string]bool{}
		snapshots[store] = map[string]bool{}
		keys, err := p.keys(store)
		if err != nil {
			return 2, err
		}
		for _, key := range keys {
			linked, err := p.linkedStore(key)
			if err != nil {
				return 2, err
			}
			if linked == store {
				paths[key] = true
				if len(visible) > 1 {
					dirs[filepath.Dir(key)] = true
				}
			} else if !p.removed(store, key) {
				snapshots[store][key] = true
			}
		}
		locations[store] = slices.Sorted(maps.Keys(dirs))
		for dir := range dirs {
			sources.record(dir, store)
		}
	}
	for store, keys := range snapshots {
		for key := range keys {
			if len(visible) == 1 || sources.expected(key) == store {
				paths[key] = true
			}
		}
	}
	detachedKeys, err := p.listDetached()
	if err != nil {
		return 2, err
	}
	detached := map[string]bool{}
	for _, key := range detachedKeys {
		detached[key] = true
		paths[key] = true
	}
	if requested != "" {
		paths = map[string]bool{requested: true}
	}
	groups := map[string][]string{}
	attention := map[string]bool{}
	markers := map[string]groupMarker{}
	attentionCount := 0
	exitCode := 0
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		store, err := p.linkedStore(key)
		if err != nil {
			return 2, err
		}
		path := filepath.Join(p.root, key)
		kind, inspectErr := workingKind(p.root, path, store)
		if inspectErr != nil {
			kind = "inaccessible: " + inspectErr.Error()
			exitCode = 1
		}
		ignored, err := p.ignored(key)
		if err != nil {
			return 2, err
		}
		needsAttention := detached[key] || (store != "" && !ignored) || (store == "" && (ignored || kind != "missing"))
		if needsAttention {
			attentionCount++
		}
		if quiet {
			continue
		}
		display := scopedPath(p.scope, key)
		owner := store
		if owner == "" && detached[key] {
			owner = p.detachedStore(key)
		}
		if owner == "" {
			if len(visible) == 1 {
				owner = visible[0]
			} else {
				owner = sources.expected(key)
			}
		}
		removed := owner != "" && p.removed(owner, key)
		state := kind
		if kind == "file" && snapshots[owner][key] && ignored && !detached[key] {
			state = "local file in place of an expected link"
		}
		if requested != "" {
			field("File", display)
			if detached[key] {
				state += " (detached)"
			}
			say("  State: " + state)
			if kind == "external symlink" || kind == "broken symlink" {
				target, err := os.Readlink(path)
				if err != nil {
					return 2, err
				}
				say("  Target: " + shortPath(target))
			}
			if ignored {
				say("  Ignore rules: matched")
			} else {
				say("  Ignore rules: outside ignore rules")
			}
			if removed {
				say("  Removed from future syncs")
			}
			if owner != "" {
				dir, err := p.storeDir(owner)
				if err != nil {
					return 2, err
				}
				field("  Storage", owner)
				say(styled(os.Stdout, detailStyle, "  Directory: "+dir))
			} else {
				say("  Storage: multiple stores in this subtree")
				for _, name := range visible {
					dir, err := p.storeDir(name)
					if err != nil {
						return 2, err
					}
					say("    " + name + "  " + dir)
				}
			}
			return exitCode, nil
		}
		label := strings.ToUpper(state[:1]) + state[1:]
		if inspectErr != nil {
			label = "Cannot inspect"
			display += " — " + inspectErr.Error()
		}
		if detached[key] {
			label = "Detached (" + kind + ")"
		}
		if !ignored {
			label += " — outside ignore rules"
		}
		if removed {
			label += " — removed from future syncs"
		}
		if store == "" && owner != "" && len(visible) > 1 {
			label += " · " + owner
		}
		groups[label] = append(groups[label], display)
		attention[label] = needsAttention
		switch {
		case detached[key]:
			markers[label] = neutralMarker
		case needsAttention:
			markers[label] = issueMarker
		case store != "":
			markers[label] = successMarker
		default:
			markers[label] = neutralMarker
		}
	}
	if quiet {
		if attentionCount > 0 {
			return 0, nil
		}
		return 1, nil
	}
	for _, store := range visible {
		dir, err := p.storeDir(store)
		if err != nil {
			return 2, err
		}
		label := store
		if useDefault {
			label += " (default)"
		}
		field("Storage", label)
		say(styled(os.Stdout, detailStyle, "  Directory: "+dir))
		if len(locations[store]) > 0 {
			say("  Linked in:")
			for _, dir := range locations[store] {
				say("    " + scopedPath(p.scope, dir))
			}
		}
	}
	if len(groups) == 0 {
		say("No managed files in this subtree.")
	}
	labels := slices.Sorted(maps.Keys(groups))
	for _, first := range []bool{true, false} {
		for _, label := range labels {
			if attention[label] == first {
				say("")
				writeGroup(os.Stdout, label, groups[label], markers[label])
			}
		}
	}
	if len(paths) > 0 && terminal(os.Stdout) {
		say("")
		say(styled(os.Stdout, detailStyle, fmt.Sprintf("Files %d · Need attention %d", len(paths), attentionCount)))
	}
	return exitCode, nil
}
