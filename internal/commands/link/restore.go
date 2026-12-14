package link

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"syscall"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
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
	keys = slices.Compact(keys)
	if opts.Mode != "" {
		return selected(p, keys, store, opts, nil, stop, broken)
	}
	return batch.Run(p.Scope, "link", keys, false, stop, func(key string) (string, error) {
		c, err := automatic(p, key, store, opts, broken[key])
		if err != nil {
			return "", err
		}
		if !opts.DryRun && c.work != "" {
			if err := c.applyTo(p, store, nil); err != nil {
				return "", err
			}
		}
		return c.actionName, nil
	}, describe(store, opts), nil)
}

// Automatic linking only visits stored paths and confirmed broken links.
// A result without a work path reports an unchanged entry.
func automatic(p *worktree.Tree, key, store string, opts execution.Options, broken string) (change, error) {
	if broken != "" {
		if !opts.Prune {
			return change{actionName: "broken"}, nil
		}
		c, err := prepare(p, key, store, opts)
		if err == nil && c.actionName != "prune" {
			return change{}, errors.New("Link changed. Check it with stowaway status.")
		}
		return c, err
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return change{}, err
	}
	if !ignored {
		return change{actionName: "ignored"}, nil
	}
	work, local, err := p.Inspect(key)
	if err != nil {
		return change{}, err
	}
	if local != nil {
		if local.Mode()&os.ModeSymlink != 0 {
			owner, err := p.LinkedStore(key)
			if err != nil {
				return change{}, err
			}
			if owner == store {
				return change{actionName: "linked"}, nil
			}
			if owner != "" {
				return change{}, errors.New("This link belongs to another store. Check stowaway status.")
			}
			local, err = os.Stat(work)
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				return change{actionName: "external-broken"}, nil
			}
			if err != nil {
				return change{}, err
			}
		}
		if !local.Mode().IsRegular() {
			return change{}, errors.New("A directory or special file occupies this path. Move it before linking.")
		}
		if opts.Mode == "" {
			return change{actionName: "local"}, nil
		}
	}
	// A missing file has no local edits to publish. Restore it in either mode.
	if local == nil {
		opts.Mode = ""
	}
	c, err := prepare(p, key, store, opts)
	if err == nil && (c.actionName == "create" || local == nil && c.actionName != "restore") {
		return change{}, errors.New("File changed during selection. Check stowaway status.")
	}
	return c, err
}

func describe(store string, opts execution.Options) func(string, string) batch.Description {
	return func(action, path string) batch.Description {
		switch action {
		case "ignored":
			return batch.Description{Title: "Outside ignore rules", Unchanged: true, Hint: hints.OutsideRules}
		case "local":
			return batch.Description{Title: "Local files kept", Unchanged: true, Hint: hints.Local(path, opts.Storage)}
		case "linked":
			return batch.Description{CountOnly: func(n int) string {
				if n == 1 {
					return "1 file is already linked"
				}
				return fmt.Sprintf("All %d files are already linked", n)
			}}
		case "broken":
			return batch.Description{Title: "Broken links", Unchanged: true, Issue: true, Hint: hints.Broken(path, opts.Storage)}
		case "external-broken":
			return batch.Description{Title: "Broken external links", Unchanged: true, Issue: true, Hint: hints.BrokenExternal}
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
