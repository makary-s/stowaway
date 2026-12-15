package filesystem

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// CopyTree publishes a new, independent tree without replacing an existing entry.
func CopyTree(src, dst string) error {
	var policy PathPolicy
	version, err := policy.TreeVersion(src, false)
	if err != nil {
		return err
	}
	return policy.ReplaceTree(src, dst, version, "", false)
}

// ReplaceTree copies ordinary files and directories only. An empty dstVersion
// requires a new destination. allowLinks only applies to the displaced tree.
func (policy PathPolicy) ReplaceTree(src, dst, srcVersion, dstVersion string, allowLinks bool) error {
	return policy.PublishTree(src, dst, srcVersion, dstVersion, allowLinks, nil)
}

// PublishTree keeps the displaced snapshot until the working link is installed.
func (policy PathPolicy) PublishTree(src, dst, srcVersion, dstVersion string, allowLinks bool, connect func() error) error {
	var check func(string) error
	if dstVersion != "" {
		check = policy.treeCheck(dstVersion, allowLinks)
	}
	return policy.copyAndInstall(src, dst, srcVersion, check, connect)
}

// MaterializeTree replaces a managed link with a copy of the shared directory.
func (policy PathPolicy) MaterializeTree(work, snap, previous string) error {
	version, err := policy.TreeVersion(snap, false)
	if err != nil {
		return err
	}
	return policy.copyAndInstall(snap, work, version, func(path string) error {
		if !PointsTo(path, previous) {
			return fmt.Errorf("link changed: %s", work)
		}
		return nil
	}, nil)
}

func (policy PathPolicy) copyAndInstall(src, dst, version string, check func(string) error, connect func() error) error {
	if err := disjointTrees(src, dst); err != nil {
		return err
	}
	prepare := func(stage string) error {
		copied, err := treeScan{policy: policy}.scan(src, stage)
		if err != nil {
			return err
		}
		if copied != version {
			return fmt.Errorf("directory changed while copying %s", src)
		}
		return policy.treeCheck(version, false)(src)
	}
	return policy.swapTree(dst, prepare, check, version, connect)
}

// InstallTree connects an ordinary directory after checking its full contents.
func (policy PathPolicy) InstallTree(work, snap, workVersion, snapVersion string, allowLinks bool) error {
	if err := disjointTrees(work, snap); err != nil {
		return err
	}
	if err := policy.treeCheck(snapVersion, false)(snap); err != nil {
		return err
	}
	prepare := func(stage string) error { return os.Symlink(snap, stage) }
	return policy.swapTree(work, prepare, policy.treeCheck(workVersion, allowLinks), "", func() error {
		return policy.treeCheck(snapVersion, false)(snap)
	})
}

// Staging inside the source would make a copy recursively include itself.
func disjointTrees(a, b string) error {
	// Resolve only the parents. The entry being materialized is itself a link.
	for _, path := range []*string{&a, &b} {
		dir, err := filepath.EvalSymlinks(filepath.Dir(*path))
		if err != nil {
			return err
		}
		*path = filepath.Join(dir, filepath.Base(*path))
	}
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, err := filepath.Rel(pair[0], pair[1])
		if err != nil {
			return err
		}
		if filepath.IsLocal(rel) {
			return fmt.Errorf("directories overlap: %s and %s", a, b)
		}
	}
	return nil
}

func (policy PathPolicy) treeCheck(version string, allowLinks bool) func(string) error {
	return func(path string) error {
		got, err := policy.TreeVersion(path, allowLinks)
		if err != nil {
			return err
		}
		if got != version {
			return errors.New("directory changed during operation")
		}
		return nil
	}
}

// A failure to clean up an old tree after committing must not cause the
// caller to undo a snapshot that the working link now points to.
type committedTreeError struct{ error }

// A changed entry stays private if restoring it would overwrite a concurrent edit.
// Keep a descriptor for cleanup so renaming an ancestor cannot redirect deletion.
func withTreeStage(path string, use func(string) (bool, error)) error {
	dir, err := os.MkdirTemp(filepath.Dir(path), ".stowaway-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	stage := filepath.Join(dir, "entry")
	discard, err := use(stage)
	if discard {
		if cleanup := discardTree(root); cleanup != nil {
			problem := fmt.Errorf("could not clean up %s: %w", stage, cleanup)
			if err == nil {
				return committedTreeError{problem}
			}
			return errors.Join(err, problem)
		}
	}
	return err
}

// A copied directory may have read-only permissions. Relax them only on
// private, discarded directories, never on a linked target or a regular file.
func discardTree(root *os.Root) error {
	if err := root.RemoveAll("entry"); !errors.Is(err, os.ErrPermission) {
		return err
	}
	err := fs.WalkDir(root.FS(), "entry", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		return root.Chmod(path, 0700)
	})
	if err != nil {
		return err
	}
	return root.RemoveAll("entry")
}

func (policy PathPolicy) swapTree(path string, prepare, check func(string) error, version string, connect func() error) error {
	return policy.swapTreeAt(path, path, prepare, check, version, connect)
}

func (policy PathPolicy) swapTreeAt(stagePath, path string, prepare, check func(string) error, version string, connect func() error) error {
	return withTreeStage(stagePath, func(stage string) (bool, error) {
		if err := prepare(stage); err != nil {
			return true, err
		}
		replacement, err := os.Lstat(stage)
		if err != nil {
			return true, err
		}
		unchanged := func(at string) bool {
			info, err := os.Lstat(at)
			return err == nil && os.SameFile(info, replacement) &&
				(!info.IsDir() || policy.treeCheck(version, false)(at) == nil)
		}
		if check == nil {
			err = moveNew(stage, path)
		} else {
			err = Exchange(stage, path)
		}
		if err != nil {
			return true, fmt.Errorf("cannot publish %s safely: %w", path, err)
		}
		if check != nil {
			err = check(stage)
		}
		if err == nil && connect != nil {
			err = connect()
		}
		if _, committed := errors.AsType[committedTreeError](err); err == nil || committed {
			if check != nil && connect != nil {
				if changed := check(stage); changed != nil {
					return false, committedTreeError{fmt.Errorf("previous entry changed and was retained at %s: %w", stage, changed)}
				}
			}
			return true, err
		}
		if unchanged(path) {
			var rollback error
			if check == nil {
				rollback = moveNew(path, stage)
			} else {
				rollback = Exchange(path, stage)
			}
			if rollback == nil && unchanged(stage) {
				return true, fmt.Errorf("%w. Restored %s", err, path)
			}
		}
		if check == nil {
			if _, e := os.Lstat(stage); os.IsNotExist(e) {
				return false, fmt.Errorf("%w. Check the new directory at %s", err, path)
			}
		}
		return false, fmt.Errorf("%w. Check %s and the retained entry at %s", err, path, stage)
	})
}

// ForgetTree displaces and rechecks the tree before deleting anything in it.
func (policy PathPolicy) ForgetTree(path, version string, allowLinks bool) error {
	return withTreeStage(path, func(stage string) (bool, error) {
		if err := moveNew(path, stage); err != nil {
			return false, err
		}
		if err := policy.treeCheck(version, allowLinks)(stage); err != nil {
			if restore := moveNew(stage, path); restore != nil {
				return false, fmt.Errorf("%w. Could not restore %s (%v). Entry retained at %s", err, path, restore, stage)
			}
			return false, fmt.Errorf("%w. Restored %s", err, path)
		}
		return true, nil
	})
}

// RedirectTree keeps existing absolute links live across a project merge.
// Both roots are siblings. Verify the displaced tree and the union before
// discarding the old contents, including on a concurrent editor save.
func RedirectTree(meta, from, to, version, targetVersion string) error {
	var policy PathPolicy
	prepare := func(stage string) error { return os.Symlink(filepath.Base(to), stage) }
	return policy.swapTreeAt(filepath.Join(meta, "merge"), from, prepare, policy.treeCheck(version, true), "", func() error {
		return policy.treeCheck(targetVersion, true)(to)
	})
}

// RedirectEmptyTree replaces only directory scaffolding left by forgotten files.
func RedirectEmptyTree(meta, path, target string) error {
	var policy PathPolicy
	prepare := func(stage string) error { return os.Symlink(target, stage) }
	check := func(stage string) error {
		entries, _, err := policy.TreeEntries(stage)
		if err != nil {
			return err
		}
		for key, entry := range entries {
			if !entry.Mode.IsDir() {
				return fmt.Errorf("unexpected entry in empty container: %s", filepath.Join(path, key))
			}
		}
		return nil
	}
	return policy.swapTreeAt(filepath.Join(meta, "merge"), path, prepare, check, "", nil)
}

// Keep partial copies outside snapshot roots, including after process death.
func CopyMergeTree(meta, src, dst string, redirects map[string]string) error {
	return withTreeStage(filepath.Join(meta, "merge"), func(stage string) (bool, error) {
		scan := treeScan{redirects: redirects}
		if _, err := scan.scan(src, stage); err != nil {
			return true, err
		}
		return true, moveNew(stage, dst)
	})
}
