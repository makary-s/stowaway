package link

import (
	"errors"
	"maps"
	"os"
	"slices"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

func restore(p *worktree.Tree, store string, opts execution.Options, stop func() bool) (int, error) {
	keys, err := p.Storage.Keys(store)
	if err != nil {
		return 2, err
	}
	broken, err := p.BrokenLinks()
	if err != nil {
		return 2, err
	}
	for key, owner := range broken {
		if opts.Storage != "" && owner != store {
			delete(broken, key)
		}
	}
	keys = append(keys, slices.Collect(maps.Keys(broken))...)
	slices.Sort(keys)
	return batch.Run(p.Scope, "link", slices.Compact(keys), false, stop, func(key string) (string, error) {
		if broken[key] != "" {
			if !opts.Prune {
				return "broken", nil
			}
			c, err := prepare(p, key, store, opts)
			if err != nil {
				return "", err
			}
			if c.actionName != "prune" {
				return "", errors.New("Link changed. Check it with stowaway status.")
			}
			if !opts.DryRun {
				err = c.applyTo(p, store, nil)
			}
			return "prune", err
		}
		ignored, err := p.Ignored(key)
		if err != nil {
			return "", err
		}
		if !ignored {
			return "ignored", nil
		}
		work, local, err := p.Inspect(key)
		if err != nil {
			return "", err
		}
		if local != nil {
			if local.Mode().IsRegular() {
				return "local", nil
			}
			if owner, err := p.LinkedStore(key); err != nil {
				return "", err
			} else if owner == store {
				return "linked", nil
			}
			return "", errors.New("Another entry occupies this path. Inspect it with stowaway status.")
		}
		snap, err := p.Storage.SnapshotPath(store, key, false)
		if err != nil {
			return "", err
		}
		if err = filesystem.RequireFile(snap); err != nil {
			return "", err
		}
		if !opts.DryRun {
			if _, err = filesystem.CheckedPath(p.Root, key, true); err == nil {
				err = os.Symlink(snap, work)
			}
		}
		return "restore", err
	}, describe(store, opts), nil)
}

func describe(store string, opts execution.Options) func(string) batch.Description {
	selector := ""
	if opts.Storage != "" {
		selector = " -s " + output.Arg(store)
	}
	return func(action string) batch.Description {
		switch action {
		case "ignored":
			return batch.Description{Title: "Outside ignore rules", Unchanged: true, Hint: "Check your project's ignore rules before linking."}
		case "local":
			return batch.Description{Title: "Local files kept", Unchanged: true, Hint: "To compare versions, run\nstowaway diff" + selector}
		case "linked":
			return batch.Description{Title: "Already linked to " + store, Unchanged: true}
		case "broken":
			return batch.Description{Title: "Broken links", Unchanged: true, Issue: true, Hint: "Shared files no longer exist. To remove these links, run\nstowaway link --prune" + selector}
		}
		title, future := "Linked to "+store, "link to "+store
		switch action {
		case "create":
			title, future = "Shared in "+store, "share in "+store
		case "replace":
			title, future = "Replaced local files with shared links", "replace local files with shared links"
		case "overwrite":
			title, future = "Replaced shared files in all linked copies", "replace shared files in all linked copies"
		case "prune":
			title, future = "Removed broken links", "remove broken links"
		}
		if opts.DryRun {
			title = "Would " + future
		}
		return batch.Description{Title: title, Preview: opts.DryRun}
	}
}
