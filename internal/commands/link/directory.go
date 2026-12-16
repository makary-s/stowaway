package link

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/project"
	"stowaway/internal/worktree"
)

var errExternal = errors.New("External link kept")
var errNested = errors.New("Directory contains a protected link")

func (a *plan) checkDirectory(p *worktree.Tree, force bool) error {
	if err := p.CheckDirectoryIgnore(a.key); err != nil {
		if !force || (err != project.ErrDirectoryNotIgnored && err != project.ErrLinkNotIgnored) {
			return err
		}
		a.ignoreBypassed = true
	}
	return p.CheckDirectoryUntracked(a.key)
}

func (a *plan) inspectTree(p *worktree.Tree, store string, opts execution.Options) error {
	if err := a.checkDirectory(p, opts.Force); err != nil {
		return err
	}
	for _, pair := range [][2]string{{a.source, p.Directory}, {p.Directory, a.source}, {a.source, a.work}} {
		if pair[0] == a.work && pair[1] == a.work {
			continue
		}
		if rel, err := filepath.Rel(pair[0], pair[1]); err == nil && filepath.IsLocal(rel) {
			return errors.New("Directory overlaps the store or contains the link itself. Choose a separate directory.")
		}
	}
	var err error
	a.tree = true
	a.allowLinks = opts.ReplaceSymlinks
	if opts.Mode == "merge" {
		return a.planMerge(p, store)
	}
	a.snap, err = p.Storage.DirectoryPath(store, a.key, false)
	if err != nil {
		return err
	}
	a.localVersion, err = p.Paths.TreeVersion(a.source, opts.ReplaceSymlinks && opts.Mode == "use-shared")
	if err != nil {
		return treeError(err, opts.Mode == "use-shared")
	}
	info, err := filesystem.Entry(a.snap)
	if err != nil || info == nil {
		return err
	}
	a.sharedVersion, err = p.Paths.TreeVersion(a.snap, opts.ReplaceSymlinks && opts.Mode == "use-local")
	if err != nil {
		return treeError(err, opts.Mode == "use-local")
	}
	a.action = "overwrite"
	if a.localVersion == a.sharedVersion {
		a.action = "preserve"
	}
	return nil
}

func treeError(err error, displaced bool) error {
	if errors.Is(err, filesystem.ErrTreeSymlink) && displaced {
		return fmt.Errorf("%w: %w. To discard the entire tree including nested links, add --replace-symlinks. Preview with --dry-run.", errNested, err)
	}
	return err
}

func (c change) applyTree(p *worktree.Tree, store string, replaced map[string]bool) error {
	opts := execution.Options{Force: c.ignoreBypassed, ReplaceSymlinks: c.allowLinks}
	if c.actionName == "merge" {
		opts.Mode = "merge"
	} else if c.actionName == "replace" {
		opts.Mode = "use-shared"
	} else if c.action == "overwrite" {
		opts.Mode = "use-local"
	}
	current, err := inspect(p, store, c.key, opts)
	if err != nil {
		return err
	}
	if current != c.plan {
		return execution.ErrStale
	}
	if err = c.checkChain(replaced); err != nil {
		return err
	}
	switch c.action {
	case "merge":
		return p.Storage.MergeDirectory(store, c.key, c.work, c.snap, p.Paths, c.union, c.ignoreBypassed)
	case "linked":
		return nil
	case "restore":
		if _, err := filesystem.CheckedPath(p.Root, c.key, true); err != nil {
			return err
		}
		return os.Symlink(c.snap, c.work)
	}
	connect := func() error {
		if _, err := filesystem.CheckedPath(p.Root, c.key, false); err != nil {
			return err
		}
		if c.link != "" {
			return filesystem.ReplaceLink(c.work, c.link, c.snap)
		}
		target := c.localVersion
		if c.actionName == "replace" {
			target = c.sharedVersion
		}
		return p.Paths.InstallTree(c.work, c.snap, c.localVersion, target, c.allowLinks)
	}
	if c.actionName == "replace" || c.action == "preserve" {
		return connect()
	}
	dst, err := p.Storage.DirectoryPath(store, c.key, true)
	if err != nil {
		return err
	}
	if dst != c.snap {
		return execution.ErrStale
	}
	if c.sharedVersion == "" {
		return p.Storage.PublishEntry(store, c.key, c.work, func(dest string) error {
			return p.Paths.ReplaceTree(c.source, dest, c.localVersion, "", false)
		}, connect)
	}
	return p.Paths.PublishTreeAt(filepath.Join(p.Directory, ".stowaway", "replace"), c.source, c.snap, c.localVersion, c.sharedVersion, c.allowLinks, connect)
}
