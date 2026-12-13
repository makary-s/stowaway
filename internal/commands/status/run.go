package status

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, requested string, quiet bool) (int, error) {
	visible, err := p.Connected()
	if err != nil {
		return 2, err
	}
	useDefault := len(visible) == 0
	if useDefault {
		visible = []string{p.Storage.DefaultStore()}
	}
	paths := map[string]bool{}
	sources := directoryStores{}
	snapshots := map[string]map[string]bool{}
	locations := map[string][]string{}
	for _, store := range visible {
		dirs := map[string]bool{}
		snapshots[store] = map[string]bool{}
		keys, err := p.Storage.Keys(store)
		if err != nil {
			return 2, err
		}
		for _, key := range keys {
			linked, err := p.LinkedStore(key)
			if err != nil {
				return 2, err
			}
			if linked == store {
				paths[key] = true
				if len(visible) > 1 {
					dirs[filepath.Dir(key)] = true
				}
			} else if !p.Storage.Removed(store, key) {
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
	detachedKeys, err := p.Storage.ListDetached()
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
	markers := map[string]output.GroupMarker{}
	attentionCount := 0
	exitCode := 0
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		store, err := p.LinkedStore(key)
		if err != nil {
			return 2, err
		}
		path := filepath.Join(p.Root, key)
		kind, inspectErr := workingKind(p.Root, path, store)
		if inspectErr != nil {
			kind = "inaccessible: " + inspectErr.Error()
			exitCode = 1
		}
		ignored, err := p.Ignored(key)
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
		display := output.ScopedPath(p.Scope, key)
		owner := store
		if owner == "" && detached[key] {
			owner = p.Storage.DetachedStore(key)
		}
		if owner == "" {
			if len(visible) == 1 {
				owner = visible[0]
			} else {
				owner = sources.expected(key)
			}
		}
		removed := owner != "" && p.Storage.Removed(owner, key)
		state := kind
		if kind == "file" && snapshots[owner][key] && ignored && !detached[key] {
			state = "local file in place of an expected link"
		}
		if requested != "" {
			output.Field("File", display)
			if detached[key] {
				state += " (detached)"
			}
			output.Say("  State: " + state)
			if kind == "external symlink" || kind == "broken symlink" {
				target, err := os.Readlink(path)
				if err != nil {
					return 2, err
				}
				output.Say("  Target: " + output.ShortPath(target))
			}
			if ignored {
				output.Say("  Ignore rules: matched")
			} else {
				output.Say("  Ignore rules: outside ignore rules")
			}
			if removed {
				output.Say("  Removed from future syncs")
			}
			if owner != "" {
				dir, err := p.Storage.StoreDir(owner)
				if err != nil {
					return 2, err
				}
				output.Field("  Storage", owner)
				output.Detail("  Directory: " + dir)
			} else {
				output.Say("  Storage: multiple stores in this subtree")
				for _, name := range visible {
					dir, err := p.Storage.StoreDir(name)
					if err != nil {
						return 2, err
					}
					output.Say("    " + name + "  " + dir)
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
			markers[label] = output.NeutralMarker
		case needsAttention:
			markers[label] = output.IssueMarker
		case store != "":
			markers[label] = output.SuccessMarker
		default:
			markers[label] = output.NeutralMarker
		}
	}
	if quiet {
		if attentionCount > 0 {
			return 0, nil
		}
		return 1, nil
	}
	for _, store := range visible {
		dir, err := p.Storage.StoreDir(store)
		if err != nil {
			return 2, err
		}
		label := store
		if useDefault {
			label += " (default)"
		}
		output.Field("Storage", label)
		output.Detail("  Directory: " + dir)
		if len(locations[store]) > 0 {
			output.Say("  Linked in:")
			for _, dir := range locations[store] {
				output.Say("    " + output.ScopedPath(p.Scope, dir))
			}
		}
	}
	if len(groups) == 0 {
		output.Say("No managed files in this subtree.")
	}
	labels := slices.Sorted(maps.Keys(groups))
	for _, first := range []bool{true, false} {
		for _, label := range labels {
			if attention[label] == first {
				output.Say("")
				output.WriteGroup(os.Stdout, label, groups[label], markers[label])
			}
		}
	}
	if len(paths) > 0 && output.Terminal(os.Stdout) {
		output.Say("")
		output.Detail(fmt.Sprintf("Files %d · Need attention %d", len(paths), attentionCount))
	}
	return exitCode, nil
}
