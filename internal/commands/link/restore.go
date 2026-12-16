package link

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"

	"stowaway/internal/project"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

func restore(p *worktree.Tree, store string, opts execution.Options, stop func() bool, showIssues bool) (int, error) {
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
	var fresh map[string]bool
	if opts.Discover {
		if len(p.DefaultLinks) == 0 && !opts.JSON {
			output.Hint("No default patterns configured. Check your settings with\nstowaway config")
		}
		fresh, err = defaultCandidates(p, keys, store)
		if err != nil {
			return 2, err
		}
		keys = append(keys, slices.Collect(maps.Keys(fresh))...)
	}
	pruned := make(map[string]bool)
	plan := func(key string) (change, error) {
		if opts.DryRun && len(pruned) > 0 {
			for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
				if pruned[parent] {
					return previewBelowPruned(p, key, store, parent, opts)
				}
			}
		}
		if _, ok := fresh[key]; !ok {
			return automatic(p, key, store, opts, broken[key])
		}
		// Never promote a changed candidate to replacement or symlink import.
		a, err := inspect(p, store, key, execution.Options{})
		if project.IsTracked(err) {
			return change{actionName: "tracked"}, nil
		}
		if err != nil {
			return change{}, err
		}
		if a.action != "create" || a.link != "" || a.tree != fresh[key] {
			return change{}, errors.New("File changed before sharing. Check stowaway status.")
		}
		return change{plan: a, actionName: a.action}, nil
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	setup := showIssues && !opts.DryRun
	if setup && len(keys) == 0 {
		output.Heading("No shared files here yet.")
		output.Hint(hints.Start(len(p.DefaultLinks) > 0))
		return 0, nil
	}
	sharedNew := false
	code, err := batch.Run(p.Scope, "link", keys, false, stop, func(key string) (outcome, error) {
		c, err := plan(key)
		if err != nil {
			return outcome{}, err
		}
		if opts.DryRun && c.actionName == "prune" {
			pruned[key] = true
		}
		if !opts.DryRun && c.work != "" {
			if err := c.applyTo(p, store, nil); err != nil {
				return outcome{}, err
			}
			sharedNew = sharedNew || c.actionName == "create"
		}
		if setup && (c.actionName == "broken" || c.actionName == "external-broken") {
			return outcome{action: "reported-by-status"}, nil
		}
		return c.outcome(), nil
	}, describe(p, store, opts), nil, opts)
	if sharedNew && code == 0 && !opts.JSON && !stop() {
		hintNextCopy(p, store)
	}
	return code, err
}

// Automatic linking only visits stored paths and confirmed broken links.
// A result without a work path reports an unchanged entry.
func automatic(p *worktree.Tree, key, store string, opts execution.Options, broken string) (change, error) {
	if err := p.Paths.Check(key); err != nil {
		if opts.RestoreOnly {
			return change{}, err
		}
		return change{actionName: "metadata"}, nil
	}
	if broken != "" {
		if !opts.Prune {
			return change{actionName: "broken"}, nil
		}
		c, err := prepare(p, key, store, opts)
		if err == nil && c.actionName != "prune" && c.actionName != "unknown-kind" {
			return change{}, errors.New("Link changed. Check it with stowaway status.")
		}
		return c, err
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return change{}, err
	}
	if !ignored && !opts.Force {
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
		dir, e := p.Storage.IsDirectory(store, key)
		if e != nil {
			return change{}, e
		}
		if local.IsDir() != dir || !local.Mode().IsRegular() && !local.IsDir() {
			return change{}, execution.Problem{Code: "path_occupied", Message: "Local and shared types differ. Move the local entry before linking."}
		}
		if tracked, err := p.Tracked(key); err != nil {
			return change{}, err
		} else if tracked {
			return change{actionName: "tracked"}, nil
		}
		if _, e := os.Readlink(work); e == nil {
			return change{actionName: "protected"}, nil
		}
		return change{actionName: "local"}, nil
	}
	// Bulk --prune also restores missing files. An explicit path only prunes.
	opts.Prune = false
	c, err := prepare(p, key, store, opts)
	return restoreOutcome(c, err, opts)
}

// Sorted bulk restores visit a broken parent first. During a preview that
// link still blocks inspection. Validate the stored child as a missing path
// without following the link or changing the real working copy.
func previewBelowPruned(p *worktree.Tree, key, store, parent string, opts execution.Options) (change, error) {
	view := *p
	view.Config = p.PreviewAfterPrune(parent)
	if view.Paths.Check(key) != nil {
		return change{actionName: "metadata"}, nil
	}
	ignored, err := view.Ignored(key)
	if err != nil {
		return change{}, err
	}
	if !ignored {
		return change{actionName: "ignored"}, nil
	}
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return change{}, err
	}
	a, err := (plan{key: key, snap: snap}).restoreMissing(&view, store, false)
	return restoreOutcome(change{actionName: a.action}, err, opts)
}

func restoreOutcome(c change, err error, opts execution.Options) (change, error) {
	if !opts.RestoreOnly && errors.Is(err, project.ErrDirectoryNotIgnored) {
		return change{actionName: "ignored"}, nil
	}
	if project.IsTracked(err) && !opts.RestoreOnly {
		return change{actionName: "tracked"}, nil
	}
	if errors.Is(err, errExternal) || errors.Is(err, errNested) {
		return change{actionName: "protected"}, nil
	}
	if err == nil && c.actionName != "restore" {
		return change{}, errors.New("File changed during selection. Check stowaway status.")
	}
	return c, err
}

type outcome struct {
	action   string
	bypassed bool
}

func (c change) outcome() outcome {
	return outcome{action: c.actionName, bypassed: c.ignoreBypassed && c.actionName != "linked"}
}

func describe(p *worktree.Tree, store string, opts execution.Options) func(outcome, string) batch.Description {
	var linkedTo, sharedIn string
	if !opts.JSON && (opts.Storage != "" || len(p.Storage.StoreNames()) > 1) {
		name := "'" + store + "'"
		if strings.ContainsRune(store, '\'') || strings.IndexFunc(store, unicode.IsControl) >= 0 {
			name = strconv.Quote(store)
		}
		linkedTo, sharedIn = " to store "+name, " in store "+name
	}
	return func(o outcome, path string) batch.Description {
		action := o.action
		switch action {
		case "reported-by-status":
			return batch.Description{Action: action, Unchanged: true}
		case "ignored":
			return batch.Description{Action: action, Title: "Outside ignore rules", Unchanged: true, Hint: hints.OutsideRules}
		case "metadata":
			return batch.Description{Action: action, Title: "Protected metadata, left unchanged", Unchanged: true}
		case "tracked":
			return batch.Description{Action: action, Title: "Tracked by " + p.VCSName + ", left unchanged", Unchanged: true}
		case "covered":
			return batch.Description{Action: action, Title: "Already shared through a parent directory", Unchanged: true}
		case "protected":
			return batch.Description{Action: action, Title: "External links kept", Unchanged: true, Hint: hints.External}
		case "local":
			return batch.Description{Action: action, Title: "Local files kept", Unchanged: true, Hint: hints.Local(path, opts.Storage)}
		case "linked":
			return batch.Description{Action: action, CountOnly: func(n int) string {
				if n == 1 {
					return "1 file is already linked"
				}
				return fmt.Sprintf("All %d files are already linked", n)
			}}
		case "broken":
			return batch.Description{Action: action, Title: "Broken links", Unchanged: true, Issue: true, Hint: hints.Broken(path, opts.Storage)}
		case "unknown-kind":
			return batch.Description{Action: "broken", Title: "Broken links of unknown type", Unchanged: true, Issue: true, Hint: "Run stowaway --prune with the exact path to remove each link."}
		case "external-broken":
			return batch.Description{Action: action, Title: "Broken external links", Unchanged: true, Issue: true, Hint: hints.BrokenExternal}
		}
		result := "linked"
		title, future := "Linked"+linkedTo, "link"+linkedTo
		switch action {
		case "merge":
			result = "merged"
			title, future = "Merged into one shared directory"+sharedIn, "merge into one shared directory"+sharedIn
		case "restore":
			result = "restored"
		case "create":
			result = "shared"
			title, future = "Shared"+sharedIn, "share"+sharedIn
		case "replace":
			result = "used_shared"
			title, future = "Replaced local files with shared links", "replace local files with shared links"
		case "overwrite":
			result = "used_local"
			title, future = "Replaced shared files in all linked copies", "replace shared files in all linked copies"
		case "prune":
			result = "pruned"
			title, future = "Removed broken links", "remove broken links"
		}
		if opts.DryRun {
			title = "Would " + future
		}
		d := batch.Description{Action: result, Title: title, Preview: opts.DryRun, IgnoreBypassed: o.bypassed}
		if o.bypassed {
			d.Issue = true
			d.Hint = "Ignore rules bypassed. These links may be visible to " + p.VCSName + ". Use --force again to restore them elsewhere unless ignored."
			if opts.DryRun {
				d.Hint = "Would bypass ignore rules. These links may be visible to " + p.VCSName + "."
			}
		}
		return d
	}
}

func defaultCandidates(p *worktree.Tree, keys []string, store string) (map[string]bool, error) {
	if len(p.DefaultLinks) == 0 {
		return nil, nil
	}
	fresh := map[string]bool{}
	known := make(map[string]bool, len(keys))
	for _, key := range keys {
		known[key] = true
	}
	// After drop --keep the last link to a store may be gone. A private
	// copy must not become a new share when init selects another store.
	for _, name := range p.Storage.StoreNames() {
		if name == store {
			continue
		}
		other, err := p.Storage.Keys(name)
		if err != nil {
			return nil, err
		}
		for _, key := range other {
			known[key] = true
		}
	}
	matches, err := selection.Configured(p.Paths, p.Root, p.Scope, p.DefaultLinks, p.Ignored)
	if err != nil {
		return nil, err
	}
	for _, match := range matches {
		key, dir := match.Path, match.Kind == selection.Directory
		if known[key] {
			continue
		}
		covered := false
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			if fresh[parent] || known[parent] {
				covered = true
				break
			}
		}
		if covered {
			continue
		}
		_, info, err := p.Inspect(key)
		if err != nil {
			return nil, err
		}
		if info == nil || (dir && !info.IsDir()) || (!dir && !info.Mode().IsRegular()) {
			continue
		}
		ignored, err := p.Ignored(key)
		if err != nil {
			return nil, err
		}
		if !ignored {
			continue
		}
		if dir {
			if err := p.CheckDirectory(key); err != nil {
				if project.IsTracked(err) || errors.Is(err, project.ErrDirectoryNotIgnored) {
					continue
				}
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			// Never fold existing individual shares into a directory.
			if _, err := p.Storage.DirectoryPath(store, key, false); err != nil {
				continue
			}
		}
		fresh[key] = dir
	}
	return fresh, nil
}
