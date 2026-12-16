package filesystem

import (
	"crypto/sha256"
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

// TreeUnion binds the approval of managed links to both original inputs.
type TreeUnion struct {
	work, localVersion, sharedVersion string
}

// Individual snapshots have no physical directory hierarchy. Derive their
// common parents without writing anything, including during a dry run.
func (policy PathPolicy) unionEntries(files map[string]string) (map[string]TreeEntry, string, error) {
	entries := make(map[string]TreeEntry)
	hash := sha256.New()
	for _, key := range slices.Sorted(maps.Keys(files)) {
		if err := ValidKey(key); err != nil {
			return nil, "", err
		}
		if err := policy.Check(key); err != nil {
			return nil, "", err
		}
		for dir := filepath.Dir(key); ; dir = filepath.Dir(dir) {
			if old, ok := entries[dir]; ok {
				if !old.Mode.IsDir() {
					return nil, "", fmt.Errorf("conflicting shared paths under %q", dir)
				}
				break
			}
			entries[dir] = TreeEntry{Mode: os.ModeDir | 0700}
			if dir == "." {
				break
			}
		}
		f, info, err := OpenRegular(files[key])
		if err != nil {
			return nil, "", err
		}
		digest := sha256.New()
		n, err := io.Copy(digest, f)
		f.Close()
		if err != nil {
			return nil, "", err
		}
		if n != info.Size() {
			return nil, "", fmt.Errorf("file changed while reading %s", files[key])
		}
		entry := TreeEntry{Mode: info.Mode().Perm(), Digest: fmt.Sprintf("%x", digest.Sum(nil))}
		entries[key] = entry
		fmt.Fprintf(hash, "%q %o %s\n", key, entry.Mode, entry.Digest)
	}
	return entries, fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// PlanUnion checks every collision without writing or following a nested link.
func (policy PathPolicy) PlanUnion(work string, files map[string]string, managed func(rel, target string) (bool, error)) (TreeUnion, error) {
	local, lv, err := policy.TreeEntries(work)
	if err != nil {
		return TreeUnion{}, err
	}
	shared, sv, err := policy.unionEntries(files)
	if err != nil {
		return TreeUnion{}, err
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
		if found && !(entry.Mode.IsDir() && other.Mode.IsDir()) && entry != other {
			return TreeUnion{}, fmt.Errorf("Cannot merge %q. Local and shared entries differ in type, content or permissions.", key)
		}
	}
	return TreeUnion{work, lv, sv}, nil
}

// Stage identifies both the prepared tree and the numbered backups of
// displaced files. Their order is the sorted list of original relative paths.
type UnionRecord struct {
	Stage       string `json:"stage"`
	LocalBackup string `json:"localBackup,omitempty"`
	Local       string `json:"local"`
	Shared      string `json:"shared"`
	Result      string `json:"result"`
}

type UnionJournal struct {
	Publish func(string, string) error
	Save    func(UnionRecord) error
	Commit  func() error
}

func (policy PathPolicy) ApplyUnion(work string, files map[string]string, content, meta string, plan TreeUnion, journal UnionJournal) error {
	if err := disjointTrees(work, filepath.Dir(content)); err != nil {
		return err
	}
	local, lv, err := policy.TreeEntries(work)
	if err != nil {
		return err
	}
	union, sv, err := policy.unionEntries(files)
	if err != nil {
		return err
	}
	if plan != (TreeUnion{work, lv, sv}) {
		return errors.New("directory changed since merge preview")
	}
	for key, entry := range local {
		if entry.Mode&os.ModeSymlink == 0 {
			union[key] = entry
		}
	}
	return WithTreeStage(filepath.Join(meta, "union"), func(stage string) (bool, error) {
		if err := os.Mkdir(stage, 0700); err != nil {
			return true, err
		}
		payload := filepath.Join(stage, filepath.Base(content))
		if err := policy.copyUnion(payload, work, union, files); err != nil {
			return true, err
		}
		copied, version, err := policy.TreeEntries(payload)
		if err != nil {
			return true, err
		}
		if !maps.Equal(copied, union) {
			return true, errors.New("directory changed during merge")
		}
		record := UnionRecord{Stage: filepath.Base(filepath.Dir(stage)), Local: lv, Shared: sv, Result: version}
		if err := journal.Save(record); err != nil {
			return true, err
		}
		// Once the journal is durable recovery owns all staged inputs.
		return false, policy.ResumeUnion(work, files, content, meta, record, journal)
	})
}

func unionStage(base, name string) (string, error) {
	if !strings.HasPrefix(name, ".stowaway-") || filepath.Base(name) != name {
		return "", errors.New("invalid merge stage")
	}
	return CheckedPath(base, filepath.Join(name, "entry"), false)
}

// The same exchange prepares a redirect and preserves its original file.
// A retry can infer completion independently for every path.
type unionRedirect struct {
	path, target, backup string
}

func (policy PathPolicy) ResumeUnion(work string, files map[string]string, content, meta string, r UnionRecord, j UnionJournal) error {
	stage, err := unionStage(meta, r.Stage)
	if err != nil {
		return err
	}
	redirects := make(map[string]unionRedirect)
	for i, key := range slices.Sorted(maps.Keys(files)) {
		path := files[key]
		target, err := filepath.Rel(filepath.Dir(path), filepath.Join(content, key))
		if err != nil {
			return err
		}
		redirects[key] = unionRedirect{path, target, fmt.Sprintf("%s-%d", stage, i)}
	}
	check := func(complete bool) error {
		local := work
		if PointsTo(work, content) {
			var err error
			local, err = unionStage(filepath.Dir(work), r.LocalBackup)
			if err != nil {
				return err
			}
		} else if complete {
			return errors.New("working link changed")
		}
		if err := policy.treeCheck(r.Local, true)(local); err != nil {
			return fmt.Errorf("local tree %s: %w", local, err)
		}
		originals := make(map[string]string)
		for key, link := range redirects {
			if PointsTo(link.path, link.target) {
				originals[key] = link.backup
			} else if complete || local != work {
				return fmt.Errorf("missing redirect for %s", key)
			} else {
				originals[key] = link.path
			}
		}
		_, version, err := policy.unionEntries(originals)
		if err != nil {
			return err
		}
		if version != r.Shared {
			return errors.New("shared files changed during merge")
		}
		return nil
	}
	if err := check(false); err != nil {
		return err
	}
	if info, err := Entry(content); err != nil {
		return err
	} else if info == nil {
		items, err := os.ReadDir(stage)
		if err != nil {
			return err
		}
		if len(items) != 1 || items[0].Name() != filepath.Base(content) || !items[0].IsDir() {
			return fmt.Errorf("invalid staged entry at %s", stage)
		}
		if err := policy.treeCheck(r.Result, false)(filepath.Join(stage, filepath.Base(content))); err != nil {
			return fmt.Errorf("staged tree %s: %w", stage, err)
		}
		if err := j.Publish(stage, filepath.Dir(content)); err != nil {
			return err
		}
	}
	if err := policy.treeCheck(r.Result, false)(content); err != nil {
		return fmt.Errorf("merged tree %s: %w", content, err)
	}
	// A failed first redirect may have left an empty staging directory,
	// which the initial staging helper removes on return.
	if err := os.MkdirAll(filepath.Dir(stage), 0700); err != nil {
		return err
	}
	for _, link := range redirects {
		if PointsTo(link.path, link.target) {
			continue
		}
		if !PointsTo(link.backup, link.target) {
			if err := os.Symlink(link.target, link.backup); err != nil {
				return err
			}
		}
		if err := Exchange(link.backup, link.path); err != nil {
			return err
		}
	}
	commit := func() error {
		if err := check(true); err != nil {
			return err
		}
		if err := policy.treeCheck(r.Result, false)(content); err != nil {
			return err
		}
		if err := j.Commit(); err != nil {
			return err
		}
		// An editor may still have the displaced inode open during commit.
		if err := check(true); err != nil {
			return committedTreeError{fmt.Errorf("retained original files in %s: %w", filepath.Dir(stage), err)}
		}
		for _, link := range redirects {
			if err := os.Remove(link.backup); err != nil {
				return committedTreeError{err}
			}
		}
		_ = os.Remove(filepath.Dir(stage))
		return nil
	}
	if PointsTo(work, content) {
		return commit()
	}
	prepare := func(backup string) error {
		r.LocalBackup = filepath.Base(filepath.Dir(backup))
		if err := j.Save(r); err != nil {
			return err
		}
		return os.Symlink(content, backup)
	}
	return policy.swapTree(work, prepare, policy.treeCheck(r.Local, true), "", commit)
}

func (policy PathPolicy) copyUnion(stage, work string, union map[string]TreeEntry, files map[string]string) error {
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
		if src, ok := files[key]; ok {
			if err := CopyNew(src, dst); err != nil {
				return err
			}
		} else if err := policy.copyUnionFile(work, key, dst); err != nil {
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
