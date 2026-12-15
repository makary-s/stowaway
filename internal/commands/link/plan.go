package link

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

var (
	errMissingFile = errors.New("file not found")
	errNotIgnored  = errors.New("file is not ignored")
)

type plan struct {
	key, work, snap, source, link, action string
	tree, allowLinks, ignoreBypassed      bool
	fileDirection                         string
	localVersion, sharedVersion           string
	union                                 filesystem.TreeUnion
}

func inspect(p *worktree.Tree, store, key string, opts execution.Options) (plan, error) {
	plan := plan{key: key, action: "create"}
	ok, err := p.Ignored(key)
	if err != nil {
		return plan, err
	}
	plan.ignoreBypassed = !ok && opts.Force
	if !ok && !opts.Force {
		if _, info, e := p.Inspect(key); e == nil && info != nil && info.IsDir() {
			return plan, p.CheckDirectory(key)
		}
		if err := p.CheckFile(key); err != nil {
			return plan, err
		}
		return plan, errNotIgnored
	}
	plan.work, err = filesystem.CheckedPath(p.Root, key, false)
	if err != nil {
		return plan, err
	}
	plan.snap, err = p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return plan, err
	}
	plan.source = plan.work
	local, err := os.Lstat(plan.work)
	// Retrying --merge after recovery can find the installed directory link.
	if opts.Mode == "merge" && (errors.Is(err, os.ErrNotExist) || err == nil && local.Mode()&(os.ModeDir|os.ModeSymlink) == 0) {
		return plan, errors.New("Choose an existing local directory to merge.")
	}
	if errors.Is(err, os.ErrNotExist) {
		if dir, e := p.Storage.IsDirectory(store, key); e != nil {
			return plan, e
		} else if dir {
			plan.action, plan.tree = "restore", true
			if err := plan.checkDirectory(p, opts.Force); err != nil {
				return plan, err
			}
			plan.sharedVersion, err = p.Paths.TreeVersion(plan.snap, false)
			return plan, err
		}
		if err := p.CheckFile(key); err != nil {
			return plan, err
		}
		if err := filesystem.RequireFile(plan.snap); errors.Is(err, os.ErrNotExist) {
			return plan, errMissingFile
		} else if err != nil {
			return plan, err
		}
		plan.action = "restore"
		return plan, nil
	}
	if err != nil {
		return plan, err
	}
	if !local.IsDir() {
		if err := p.CheckFile(key); err != nil {
			return plan, err
		}
	}
	if local.Mode()&os.ModeSymlink != 0 {
		owner, err := p.LinkedStore(key)
		if err != nil {
			return plan, err
		}
		if owner == store {
			plan.action = "linked"
			plan.tree, err = p.Storage.IsDirectory(store, key)
			if err != nil || plan.tree {
				return plan, err
			}
			if opts.Mode == "merge" {
				return plan, errors.New("Choose an existing local directory to merge.")
			}
			return plan, filesystem.RequireFile(plan.snap)
		}
		if owner != "" {
			return plan, fmt.Errorf("Already linked to %s. See stowaway storage switch --help.", owner)
		}
		if !opts.ReplaceSymlinks {
			return plan, errExternal
		}
		plan.link, err = os.Readlink(plan.work)
		if err != nil {
			return plan, err
		}
		plan.source, err = filepath.EvalSymlinks(plan.work)
		if err != nil {
			return plan, fmt.Errorf("Cannot resolve the external link. Check its target and permissions: %w", err)
		}
		if err := p.CheckTarget(plan.source); err != nil {
			return plan, err
		}
	}
	info, err := os.Lstat(plan.source)
	if err != nil {
		return plan, err
	}
	if info.IsDir() {
		err = plan.inspectTree(p, store, opts)
		return plan, err
	}
	if dir, e := p.Storage.IsDirectory(store, key); e != nil {
		return plan, e
	} else if dir {
		return plan, errors.New("A shared directory occupies this path. Move the local file before linking.")
	}
	if err = filesystem.RequireFile(plan.source); err != nil {
		return plan, err
	}
	if err = unix.Access(plan.source, unix.R_OK); err != nil {
		return plan, err
	}
	plan.fileDirection = opts.Mode
	if shared, err := filesystem.Entry(plan.snap); err != nil {
		return plan, err
	} else if shared != nil {
		same, err := filesystem.Identical(plan.source, plan.snap)
		if err != nil {
			return plan, err
		}
		plan.action = "overwrite"
		if same && (opts.Mode != "use-local" || info.Mode().Perm() == shared.Mode().Perm()) {
			plan.action = "preserve"
		}
	} else if err := p.Storage.CheckFile(store, key); err != nil {
		return plan, err
	}
	return plan, nil
}

// An import must not replace its own source, even via another selected link.
func (a plan) checkChain(replaced map[string]bool) error {
	path, link := a.work, a.link
	for depth := 0; link != ""; depth++ {
		if depth >= 64 {
			return fmt.Errorf("too many links: %s", path)
		}
		if !filepath.IsAbs(link) {
			link = filepath.Dir(path) + "/" + link
		}
		dir, base := filepath.Split(link)
		parent, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		path = filepath.Join(parent, base)
		for parent := path; ; parent = filepath.Dir(parent) {
			if replaced[parent] {
				return fmt.Errorf("symlink source would also be replaced: %s", parent)
			}
			if parent == filepath.Dir(parent) {
				break
			}
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			break
		}
		link, err = os.Readlink(path)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a plan) matches(candidate, snap string) bool {
	if a.link != "" {
		if !filesystem.PointsTo(candidate, a.link) {
			return false
		}
		// A displaced relative link still belongs to the original parent.
		target := a.link
		if !filepath.IsAbs(target) {
			target = filepath.Dir(a.work) + "/" + target
		}
		resolved, err := filepath.EvalSymlinks(target)
		if err != nil || resolved != a.source {
			return false
		}
		candidate = resolved
	}
	if a.fileDirection == "use-local" {
		local, err := os.Lstat(candidate)
		if err != nil {
			return false
		}
		shared, err := os.Lstat(snap)
		if err != nil || local.Mode().Perm() != shared.Mode().Perm() {
			return false
		}
	}
	same, err := filesystem.Identical(candidate, snap)
	return err == nil && same
}

func (a plan) connect() error {
	if !a.matches(a.work, a.snap) {
		return fmt.Errorf("working file changed: %s", a.work)
	}
	return filesystem.InstallLink(a.work, a.snap, func(path string) bool { return a.matches(path, a.snap) })
}
