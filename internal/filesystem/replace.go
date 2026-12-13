package filesystem

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func PointsTo(path, target string) bool {
	v, err := os.Readlink(path)
	return err == nil && v == target
}

func Materialize(snap, work, previous string) error {
	return install(work, func(path string) error { return CopyNew(snap, path) }, func(path string) bool { return PointsTo(path, previous) }, previous == "")
}

func ReplaceLink(path, previous, next string) error {
	return InstallLink(path, next, func(old string) bool { return PointsTo(old, previous) })
}

func InstallLink(work, snap string, matches func(string) bool) error {
	return install(work, func(path string) error { return os.Symlink(snap, path) }, matches, false)
}

var ErrDifferent = errors.New("local and shared files differ")

func ConnectFile(work, snap string) error {
	equal, err := Identical(work, snap)
	if err != nil {
		return err
	}
	if !equal {
		return ErrDifferent
	}
	return InstallLink(work, snap, func(path string) bool { ok, _ := Identical(path, snap); return ok })
}

// Keep the displaced entry until it has been checked at its new name.
func install(work string, prepare func(string) error, matches func(string) bool, create bool) error {
	dir, err := os.MkdirTemp(filepath.Dir(work), ".stowaway-")
	if err != nil {
		return err
	}
	staged := filepath.Join(dir, "entry")
	defer os.Remove(dir)
	discard := true
	defer func() {
		if discard {
			os.Remove(staged)
		}
	}()
	if err = prepare(staged); err != nil {
		return err
	}
	if create {
		err := moveNew(staged, work)
		if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) {
			// Publishing a new file via link also refuses an occupied destination.
			return os.Link(staged, work)
		}
		return err
	}
	replacement, err := os.Lstat(staged)
	if err != nil {
		return err
	}
	if err = exchange(staged, work); err != nil {
		return fmt.Errorf("cannot replace %s safely (atomic exchange failed): %w", work, err)
	}
	discard = false
	if matches(staged) {
		discard = true
		return nil
	}
	current, err := os.Lstat(work)
	if err == nil && os.SameFile(current, replacement) && exchange(work, staged) == nil {
		restored, e := os.Lstat(staged)
		if e == nil && os.SameFile(restored, replacement) {
			discard = true
			return fmt.Errorf("entry changed while replacing %s, restored original", work)
		}
	}
	return fmt.Errorf("entry changed while replacing %s, displaced entry retained at %s", work, staged)
}
