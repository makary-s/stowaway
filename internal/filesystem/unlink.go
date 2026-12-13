package filesystem

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// Unlink removes a link only if its target is still the one inspected.
func Unlink(path, previous string) error {
	return discard(path, filepath.Dir(path), func(entry string) bool {
		return PointsTo(entry, previous)
	})
}

// Forget stages outside the project so an interrupted removal never adds a
// new shareable path. With --keep the copy must still match the shared file.
func Forget(path, storeDir string, original os.FileInfo, kept string) error {
	return discard(path, storeDir, func(entry string) bool {
		info, err := os.Lstat(entry)
		if err != nil || !os.SameFile(info, original) || info.Mode() != original.Mode() ||
			info.Size() != original.Size() || !info.ModTime().Equal(original.ModTime()) {
			return false
		}
		if kept != "" {
			same, err := Identical(entry, kept)
			return err == nil && same
		}
		return true
	})
}

// Check the displaced entry in a private directory. Never unlink the public
// path after a separate check, as another process can replace it in between.
func discard(path, parent string, matches func(string) bool) error {
	dir, err := os.MkdirTemp(parent, ".stowaway-unlink-")
	if err != nil {
		return err
	}
	defer os.Remove(dir)
	entry := filepath.Join(dir, "entry")
	if err := moveNew(path, entry); err != nil {
		return err
	}
	err = errors.New("file or link changed during removal")
	if matches(entry) {
		err = unix.Unlink(entry)
		if err == nil {
			return nil
		}
	}
	if restore := moveNew(entry, path); restore != nil {
		return fmt.Errorf("%w. Could not restore %s (%v). Entry retained at %s", err, path, restore, entry)
	}
	return fmt.Errorf("%w. Restored %s", err, path)
}
