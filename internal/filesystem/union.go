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

// UnionRecord binds recovery to the two inputs and the verified private copy.
type UnionRecord struct {
	Stage        string `json:"stage"`
	LocalBackup  string `json:"localBackup,omitempty"`
	SharedBackup string `json:"sharedBackup,omitempty"`
	Local        string `json:"local"`
	Shared       string `json:"shared"`
	Result       string `json:"result"`
}

// Commit removes the journal only after checking both displaced trees,
// before cleanup can leave partially deleted backups.
type UnionJournal struct {
	Save   func(UnionRecord) error
	Commit func() error
}

// ApplyUnion publishes one directory and redirects existing individual file links to it.
func (policy PathPolicy) ApplyUnion(work, snap, content, meta string, plan TreeUnion, journal UnionJournal) error {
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
		return true, policy.publishUnion(stagePath, stage, content, version, plan, journal)
	})
}

// Keep both previous trees until the working link is installed. The relative
// redirect stays within its project when the store is cloned or moved.
func (policy PathPolicy) publishUnion(stagePath, stage, content, version string, plan TreeUnion, journal UnionJournal) error {
	record := UnionRecord{Local: plan.localVersion, Shared: plan.sharedVersion, Result: version}
	prepare := func(dst string) error {
		if err := moveNew(stage, dst); err != nil {
			return err
		}
		record.Stage = filepath.Base(filepath.Dir(dst))
		return journal.Save(record)
	}
	return policy.swapTreeAt(stagePath, content, prepare, nil, version, func() error {
		return policy.connectUnion(plan.work, plan.snap, content, filepath.Dir(stagePath), record, journal)
	})
}

func unionStage(base, name string) (string, error) {
	if !strings.HasPrefix(name, ".stowaway-") || filepath.Base(name) != name {
		return "", errors.New("invalid merge stage")
	}
	return CheckedPath(base, filepath.Join(name, "entry"), false)
}

// Record each backup before exchanging entries. Even a kill immediately
// after Exchange must leave the displaced original available for validation.
func (policy PathPolicy) connectUnion(work, snap, content, meta string, r UnionRecord, j UnionJournal) error {
	target, err := filepath.Rel(filepath.Dir(snap), content)
	if err != nil {
		return err
	}
	link := func(to string, backup *string) func(string) error {
		return func(stage string) error {
			*backup = filepath.Base(filepath.Dir(stage))
			if err := j.Save(r); err != nil {
				return err
			}
			return os.Symlink(to, stage)
		}
	}
	commit := func() error {
		if !PointsTo(work, content) || !PointsTo(snap, target) {
			return errors.New("merge links changed")
		}
		if err := policy.checkUnionSources(work, snap, meta, true, true, r); err != nil {
			return err
		}
		if err := policy.treeCheck(r.Result, false)(content); err != nil {
			return err
		}
		return j.Commit()
	}
	install := func() error {
		if PointsTo(work, content) {
			return commit()
		}
		if err := policy.treeCheck(r.Result, false)(content); err != nil {
			return err
		}
		return policy.swapTree(work, link(content, &r.LocalBackup), policy.treeCheck(r.Local, true), "", commit)
	}
	if PointsTo(snap, target) {
		return install()
	}
	return policy.swapTreeAt(filepath.Join(meta, "union"), snap, link(target, &r.SharedBackup), policy.treeCheck(r.Shared, false), "", install)
}

func (policy PathPolicy) checkUnionSources(work, snap, meta string, linked, redirected bool, r UnionRecord) error {
	var err error
	if linked {
		work, err = unionStage(filepath.Dir(work), r.LocalBackup)
		if err != nil {
			return err
		}
	}
	if redirected {
		snap, err = unionStage(meta, r.SharedBackup)
		if err != nil {
			return err
		}
	}
	if err := policy.treeCheck(r.Local, true)(work); err != nil {
		return fmt.Errorf("local tree %s: %w", work, err)
	}
	if err := policy.treeCheck(r.Shared, false)(snap); err != nil {
		return fmt.Errorf("shared files %s: %w", snap, err)
	}
	return nil
}

// ResumeUnion infers completed exchanges from their exact targets.
func (policy PathPolicy) ResumeUnion(work, snap, content, meta string, r UnionRecord, j UnionJournal) error {
	stage, err := unionStage(meta, r.Stage)
	if err != nil {
		return err
	}
	target, err := filepath.Rel(filepath.Dir(snap), content)
	if err != nil {
		return err
	}
	redirected, linked := PointsTo(snap, target), PointsTo(work, content)
	if linked && !redirected {
		return errors.New("missing file redirect")
	}
	if err := policy.checkUnionSources(work, snap, meta, linked, redirected, r); err != nil {
		return err
	}
	info, err := Entry(content)
	if err != nil {
		return err
	}
	if info == nil && !redirected {
		// A successful rollback can remove the staged copy just before the
		// process exits. Both untouched originals have already been verified.
		if _, err := os.Lstat(stage); os.IsNotExist(err) {
			return j.Commit()
		}
		if err := policy.treeCheck(r.Result, false)(stage); err != nil {
			return fmt.Errorf("staged tree %s: %w", stage, err)
		}
		if err := moveNew(stage, content); err != nil {
			return err
		}
		_ = os.Remove(filepath.Dir(stage))
	}
	if err := policy.treeCheck(r.Result, false)(content); err != nil {
		return fmt.Errorf("merged tree %s: %w", content, err)
	}
	return policy.connectUnion(work, snap, content, meta, r, j)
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
