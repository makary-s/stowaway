package filesystem

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

// TreeUnion binds the approval of managed links to both original trees.
type TreeUnion struct {
	work, snap                  string
	localVersion, sharedVersion string
}

// PlanUnion checks every collision without writing or following a nested link.
func (policy PathPolicy) PlanUnion(work, snap string, managed func(rel, target string) (bool, error)) (TreeUnion, error) {
	if err := disjointTrees(work, snap); err != nil {
		return TreeUnion{}, err
	}
	local, lv, err := policy.TreeEntries(work)
	if err != nil {
		return TreeUnion{}, err
	}
	shared, sv, err := policy.TreeEntries(snap)
	if err != nil {
		return TreeUnion{}, err
	}
	for key, entry := range shared {
		if entry.Mode&os.ModeSymlink != 0 {
			return TreeUnion{}, fmt.Errorf("%w in storage: %s", ErrTreeSymlink, key)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(local)) {
		entry := local[key]
		other, found := shared[key]
		if entry.Mode&os.ModeSymlink != 0 {
			if found && other.Mode.IsRegular() && managed != nil {
				ok, err := managed(key, entry.Digest)
				if err != nil {
					return TreeUnion{}, err
				}
				if ok {
					continue
				}
			}
			return TreeUnion{}, fmt.Errorf("%w: %s", ErrTreeSymlink, key)
		}
		if !found {
			// A spelling variant on a folding volume can mask a collision.
			if info, err := Entry(filepath.Join(snap, key)); err != nil {
				return TreeUnion{}, err
			} else if info != nil {
				return TreeUnion{}, fmt.Errorf("ambiguous shared path %q", key)
			}
		} else if !(entry.Mode.IsDir() && other.Mode.IsDir()) && entry != other {
			return TreeUnion{}, fmt.Errorf("Cannot merge %q. Local and shared entries differ in type, content or permissions.", key)
		}
	}
	return TreeUnion{work, snap, lv, sv}, nil
}

// ApplyUnion keeps the old snapshots at their original paths for other worktrees.
// connect publishes the store record and calls install to replace the working tree.
func (policy PathPolicy) ApplyUnion(work, snap, meta string, plan TreeUnion, connect func(install func() error) error) error {
	local, lv, err := policy.TreeEntries(work)
	if err != nil {
		return err
	}
	shared, sv, err := policy.TreeEntries(snap)
	if err != nil {
		return err
	}
	if plan != (TreeUnion{work, snap, lv, sv}) {
		return errors.New("directory changed since merge preview")
	}
	// Store containers have synthetic permissions. Prefer local directory
	// modes and keep stored files in place of their managed links.
	union := maps.Clone(shared)
	for key, entry := range local {
		if entry.Mode&os.ModeSymlink == 0 {
			union[key] = entry
		}
	}
	stagePath := filepath.Join(meta, "union")
	return withTreeStage(stagePath, func(stage string) (bool, error) {
		if err := policy.copyUnion(stage, work, snap, union, shared); err != nil {
			return true, err
		}
		copied, version, err := policy.TreeEntries(stage)
		if err != nil {
			return true, err
		}
		if !maps.Equal(copied, union) {
			return true, errors.New("directory changed during merge")
		}
		prepare := func(dst string) error { return moveNew(stage, dst) }
		install := func() error { return policy.InstallTree(work, snap, lv, version, true) }
		return true, policy.swapTreeAt(stagePath, snap, prepare, policy.treeCheck(sv, false), version, func() error {
			if connect == nil {
				return install()
			}
			return connect(install)
		})
	})
}

func (policy PathPolicy) copyUnion(stage, work, snap string, union, shared map[string]TreeEntry) error {
	if err := os.Mkdir(stage, 0700); err != nil {
		return err
	}
	dirs := []string{"."}
	for _, key := range slices.Sorted(maps.Keys(union)) {
		if key == "." {
			continue
		}
		dst := filepath.Join(stage, key)
		if union[key].Mode.IsDir() {
			if err := os.Mkdir(dst, 0700); err != nil {
				return err
			}
			dirs = append(dirs, key)
			continue
		}
		root := work
		if _, ok := shared[key]; ok {
			root = snap
		}
		if err := policy.copyUnionFile(root, key, dst); err != nil {
			return err
		}
	}
	// Only apply restrictive modes once all children have been copied.
	for _, key := range slices.Backward(dirs) {
		if err := os.Chmod(filepath.Join(stage, key), union[key].Mode.Perm()); err != nil {
			return err
		}
	}
	return nil
}

// Reject an ancestor swapped to a symlink between the scan and the copy.
func (policy PathPolicy) copyUnionFile(root, key, dst string) error {
	const flags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open(root, flags, 0)
	if err != nil {
		return err
	}
	dir := filepath.Dir(key)
	if dir != "." {
		for part := range strings.SplitSeq(dir, "/") {
			next, err := unix.Openat(fd, part, flags, 0)
			unix.Close(fd)
			if err != nil {
				return err
			}
			fd = next
		}
	}
	parent := os.NewFile(uintptr(fd), filepath.Join(root, dir))
	defer parent.Close()
	scan := treeScan{policy: policy, hash: io.Discard}
	return scan.child(parent, filepath.Base(key), key, dst)
}

// TreeCommitted reports cleanup errors after installation. Rolling back
// metadata on such an error would orphan the new working link.
func TreeCommitted(err error) bool {
	_, committed := errors.AsType[committedTreeError](err)
	return committed
}
