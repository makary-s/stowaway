package drop

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, args []string, opts execution.Options, stop func() bool) (int, error) {
	var err error
	if opts.Forget {
		opts.Storage, err = batch.Store(p, opts.Storage, false)
	} else if opts.Storage != "" {
		_, err = p.Storage.StoreDir(opts.Storage)
	}
	if err != nil {
		return 2, err
	}
	keys := args
	if len(args) == 0 {
		keys, err = p.LinkKeys()
		if err != nil {
			return 2, err
		}
	} else {
		slices.Sort(keys)
		keys = slices.Compact(keys)
	}
	if opts.DryRun && !opts.JSON {
		output.Heading("Preview · no files will change")
	}
	if opts.Forget && !opts.JSON {
		output.Warn("Warning: --forget can delete the last copy and break links in other working copies.")
	}
	return batch.Run(p.Scope, "drop", keys, len(keys) == 1 && len(args) > 0, stop, func(key string) (result, error) {
		return update(p, key, opts, len(args) == 0)
	}, describe, failureText, opts)
}

var (
	errUnlinked = errors.New("no matching link")
	errBroken   = errors.New("broken link")
)

type result struct {
	store                                    string
	linked, keep, forget, preview, directory bool
}

func update(p *worktree.Tree, key string, opts execution.Options, bulk bool) (result, error) {
	var none result
	// Detaching a managed link is safe even if a plugin now protects its name.
	if opts.Keep || opts.Forget {
		if err := p.Paths.Check(key); err != nil {
			return none, err
		}
	}
	owner, err := p.LinkedStore(key)
	if err != nil {
		return none, err
	}
	if parent, err := p.Storage.DirectoryOwner(key); err != nil {
		return none, err
	} else if parent != "" && owner != "" && opts.Forget {
		return none, fmt.Errorf("Cannot forget an individual file in %s/. To detach just this link, run\nstowaway drop --keep %s", parent, output.Arg(output.ScopedPath(p.Scope, key)))
	} else if parent != "" && owner == "" {
		return none, fmt.Errorf("Part of shared directory %s/. To keep a local copy, run\nstowaway drop --keep %s", parent, output.Arg(output.ScopedPath(p.Scope, parent)))
	}
	if owner == "" || opts.Storage != "" && opts.Storage != owner {
		if bulk {
			return none, nil
		}
		if owner != "" {
			return none, fmt.Errorf("Linked to %s, not %s. Check the store before unlinking.", owner, opts.Storage)
		}
		if !opts.Forget {
			if broken, err := p.BrokenStore(key); err != nil {
				return none, err
			} else if broken != "" {
				return none, errBroken
			}
			return none, errUnlinked
		}
	}
	store := owner
	if store == "" {
		store = opts.Storage
	}
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return none, err
	}
	info, err := filesystem.Entry(snap)
	if err != nil {
		return none, err
	}
	dir, err := p.Storage.IsDirectory(store, key)
	if err != nil {
		return none, err
	}
	if opts.Kinds[key] == selection.Directory && !dir {
		return none, errors.New("Expected a shared directory. Remove the trailing / to unlink a file.")
	}
	if info == nil || !dir && !info.Mode().IsRegular() {
		return none, fmt.Errorf("No shared file in %s. Check the path and store with\n%s", store, hints.Status(output.ScopedPath(p.Scope, key)))
	}
	work, local, err := p.Inspect(key)
	if err != nil {
		return none, err
	}
	var previous string
	if owner != "" {
		previous, err = os.Readlink(work)
		if err != nil {
			return none, err
		}
		if current, err := p.LinkedStore(key); err != nil {
			return none, err
		} else if current != owner {
			return none, errUnlinked
		}
	}
	if dir {
		return updateDirectory(p, key, work, snap, store, local, previous, opts)
	}
	r := result{store: store, linked: owner != "", keep: opts.Keep, forget: opts.Forget, preview: opts.DryRun}
	kept := ""
	if opts.Keep {
		kept = work
	}
	if owner != "" {
		if !opts.DryRun {
			if opts.Keep {
				err = filesystem.Materialize(snap, work, previous)
			} else {
				err = filesystem.Unlink(work, previous)
			}
			if err != nil {
				return none, err
			}
		}
	} else {
		// An explicit --forget may address storage alone. Never claim --keep
		// protected a version if no matching local file actually exists.
		if local != nil && !local.Mode().IsRegular() {
			return none, errUnlinked
		}
		if opts.Keep {
			if local == nil {
				return none, fmt.Errorf("No local file to keep. Check the shared file before unlinking.\n%s", hints.Status(output.ScopedPath(p.Scope, key)))
			}
			same, err := filesystem.Identical(work, snap)
			if err != nil {
				return none, err
			}
			if !same {
				return none, errors.New(hints.Conflict(output.ScopedPath(p.Scope, key), store))
			}
		}
	}
	if opts.Forget && !opts.DryRun {
		if err := p.Storage.ForgetFile(store, key, snap, info, kept); err != nil {
			return none, fmt.Errorf("%s. Could not forget the shared file: %w", r.localOutcome(), err)
		}
	}
	return r, nil
}

func updateDirectory(p *worktree.Tree, key, work, snap, store string, local os.FileInfo, previous string, opts execution.Options) (result, error) {
	policy := p.Paths
	linked := previous != ""
	r := result{store: store, linked: linked, keep: opts.Keep, forget: opts.Forget, preview: opts.DryRun, directory: true}
	if !linked && local != nil && !local.IsDir() {
		return result{}, errUnlinked
	}
	var version string
	var err error
	if opts.Keep || opts.Forget {
		version, err = policy.TreeVersion(snap, false)
		if err != nil {
			return result{}, err
		}
	}
	if !linked && opts.Keep {
		v, e := policy.TreeVersion(work, false)
		if e != nil {
			return result{}, e
		}
		if v != version {
			return result{}, errors.New("Local and shared directories differ. Compare them before forgetting the shared version.")
		}
	}
	if opts.DryRun {
		return r, nil
	}
	if linked {
		if opts.Keep {
			err = policy.MaterializeTree(work, snap, previous)
		} else {
			err = filesystem.Unlink(work, previous)
		}
		if err != nil {
			return result{}, err
		}
	}
	if opts.Forget {
		if opts.Keep {
			v, e := policy.TreeVersion(work, false)
			if e != nil || v != version {
				return result{}, fmt.Errorf("%s. Local copy changed. Shared directory kept.", r.localOutcome())
			}
		}
		if err := p.Storage.ForgetDirectory(store, key, snap, version, policy); err != nil {
			return result{}, fmt.Errorf("%s. Could not forget the shared directory: %w", r.localOutcome(), err)
		}
	}
	return r, nil
}
