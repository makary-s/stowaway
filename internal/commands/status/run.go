package status

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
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
	hints := map[string]string{}
	var issues, neutral, linked []string
	attentionCount, detachedCount := 0, 0
	exitCode := 0
	for _, key := range slices.Sorted(maps.Keys(paths)) {
		store, err := p.LinkedStore(key)
		if err != nil {
			return 2, err
		}
		path := filepath.Join(p.Root, key)
		kind, inspectErr := workingKind(p.Root, path, store)
		if inspectErr != nil {
			exitCode = 1
		}
		ignored, err := p.Ignored(key)
		if err != nil {
			return 2, err
		}
		localOnly := detached[key] && store == "" && inspectErr == nil && (kind == "file" || kind == "missing")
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
		stored := snapshots[owner][key]
		needsAttention := inspectErr != nil || detached[key] && !localOnly ||
			store != "" && (!ignored || removed) ||
			!localOnly && stored && (ignored || kind != "missing")
		if needsAttention {
			attentionCount++
		}
		if quiet {
			continue
		}
		if localOnly {
			detachedCount++
		}
		arg := output.Arg(display)
		state := "Local only"
		switch {
		case inspectErr != nil:
			state = "Cannot inspect"
		case store != "":
			state = "Shared · linked to " + store
		case kind == "missing":
			state = "Missing"
		case kind != "file":
			state = "Not shared · " + kind
		case stored && !localOnly:
			state = "Local file instead of a shared link"
		}
		if localOnly {
			state += " · detached"
		} else if detached[key] {
			state += " · detach incomplete"
		}
		hint := ""
		switch {
		case inspectErr != nil:
			hint = "Check access to the file and its parent directories."
		case removed && store != "":
			hint = "Edits are still shared. Detach before making private changes."
			if requested != "" {
				hint = "Edits are still shared. To work privately, run\nstowaway detach " + arg
			}
		case removed:
			hint = "Sync skips this path. The stored version is kept until cleanup."
		case !ignored && store != "":
			hint = "Edits are still shared. Check your ignore rules before restoring links."
		case !ignored:
			hint = "Only ignored files can be shared. Check the project's ignore rules."
		case detached[key] && store != "":
			hint = "Edits are still shared. Check the link before retrying detach."
		case localOnly:
			hint = "Sync skips private files. For reconnection options, see\nstowaway attach --help"
			if requested != "" {
				hint = "Sync skips this path. To reconnect, run\nstowaway attach " + arg
				if kind == "file" {
					snap, err := p.Storage.SnapshotPath(owner, key, false)
					if err != nil {
						return 2, err
					}
					same, err := filesystem.Identical(path, snap)
					if err != nil {
						return 2, err
					}
					if !same {
						hint = output.DifferentVersions(arg, owner)
					}
				}
			}
		case detached[key]:
			hint = "Check what occupies this path before reconnecting the file."
		case store != "":
			if requested != "" {
				hint = "Edits are shared. For private changes, run\nstowaway detach " + arg
			}
		case kind == "broken symlink":
			hint = "Repair the link or move it aside. Even " + output.Code("sync --force") + " skips broken links."
		case kind == "directory" || kind == "special file":
			hint = "Stowaway needs a regular file. Check what occupies this path."
		case len(visible) > 1:
			hint = "In a directory that uses just one store, run\nstowaway status"
		case kind == "missing" && stored:
			hint = "To restore missing links under this directory, run\nstowaway sync"
		case kind == "missing":
			hint = "No local or shared file here. Check the path and run\nstowaway storage"
		case stored:
			hint = "Compare local files with the stored versions before replacing either."
			if requested != "" {
				hint = "Compare the file with the stored version below before replacing either."
			}
		case kind == "external symlink":
			hint = "Check the target before sharing. The link points outside this store."
		default:
			hint = "To share this file, run\nstowaway add " + arg
		}
		if requested != "" {
			marker := output.NeutralMarker
			if needsAttention {
				marker = output.IssueMarker
			} else if store != "" {
				marker = output.SuccessMarker
			}
			output.Result(output.Code(display)+" · "+state, marker)
			if inspectErr != nil {
				output.Say("  " + inspectErr.Error())
			}
			if removed {
				output.Say("  Removed from future syncs")
			}
			output.Hint(hint)
			output.Say("")
			if kind == "external symlink" || kind == "broken symlink" {
				target, err := os.Readlink(path)
				if err != nil {
					return 2, err
				}
				output.Say("  Target: " + output.Code(output.ShortPath(target)))
			}
			if ignored {
				output.Detail("  Ignore rules: matched")
			} else {
				output.Detail("  Ignore rules: no match")
			}
			if owner != "" {
				dir, err := p.Storage.StoreDir(owner)
				if err != nil {
					return 2, err
				}
				output.Detail("  Store: " + owner)
				if stored || store != "" || localOnly || removed {
					output.Detail("  Shared file: " + filepath.Join(dir, p.Project, key))
				} else {
					output.Detail("  Directory: " + dir)
				}
			} else {
				output.Say("  Storage: multiple stores under this directory")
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
		label := state
		if inspectErr != nil {
			display += " — " + inspectErr.Error()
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
		if len(groups[label]) > 1 {
			hints[label] = hint
			continue
		}
		if ignored && (localOnly || kind == "file" && stored && !detached[key]) {
			hints[label] = "Inspect this file with\nstowaway status " + arg
		} else {
			hints[label] = hint
		}
		switch {
		case localOnly:
			neutral = append(neutral, label)
		case needsAttention:
			issues = append(issues, label)
		case store != "":
			linked = append(linked, label)
		default:
			neutral = append(neutral, label)
		}
	}
	if quiet {
		if attentionCount > 0 {
			return 0, nil
		}
		return 1, nil
	}
	if len(groups) == 0 {
		output.Heading("No shared files here yet.")
		output.Hint("To share an existing ignored file\nstowaway add <file>\nExample\nstowaway add .env")
		output.Say("\n  Already shared it elsewhere? Check the project and store in both copies.")
	}
	show := func(labels []string, marker output.GroupMarker) {
		slices.Sort(labels)
		for _, label := range labels {
			output.Say("")
			output.WriteGroup(os.Stdout, label, groups[label], marker)
			output.Hint(hints[label])
		}
	}
	show(issues, output.IssueMarker)
	show(neutral, output.NeutralMarker)
	show(linked, output.SuccessMarker)
	if len(paths) > 0 && output.Terminal(os.Stdout) {
		output.Say("")
		output.Detail(fmt.Sprintf("Files %d · Need attention %d · Detached %d", len(paths), attentionCount, detachedCount))
	}
	output.Say("")
	for _, store := range visible {
		dir, err := p.Storage.StoreDir(store)
		if err != nil {
			return 2, err
		}
		label := store
		if useDefault && store != "default" {
			label += " (default)"
		}
		output.Detail("Store: " + label + " · " + dir)
		if len(locations[store]) > 0 {
			output.Say("  Linked in:")
			for _, dir := range locations[store] {
				output.Say("    " + output.Code(output.ScopedPath(p.Scope, dir)))
			}
		}
	}
	return exitCode, nil
}
