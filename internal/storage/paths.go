package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/sys/unix"

	"stowaway/internal/filesystem"
)

const marker = ".stowaway"

func entriesRoot(root string) string    { return filepath.Join(root, "v2", "entries") }
func entrySlot(root, key string) string { return filepath.Join(entriesRoot(root), key, marker) }
func entryContent(root, key string) string {
	return filepath.Join(entrySlot(root, key), filepath.Base(key))
}

func checkAddress(root, key string) error {
	if err := validEntryKey(key); err != nil {
		return err
	}
	path := entryContent(root, key)
	if len(path) >= unix.PathMax {
		return &os.PathError{Op: "shared path", Path: path, Err: unix.ENAMETOOLONG}
	}
	return nil
}

// An existing project using a different layout must never look empty.
func checkLayout(root string) error {
	info, err := filesystem.Entry(filepath.Join(root, "entries"))
	if err != nil {
		return err
	}
	if info != nil {
		return fmt.Errorf("unsupported storage format at %s. Back up the project and convert it to v2 before using this CLI", root)
	}
	return nil
}

func validEntryKey(key string) error {
	if err := filesystem.ValidKey(key); err != nil {
		return err
	}
	return (filesystem.PathPolicy{}).Check(key)
}

// Opening each component relative to the preceding descriptor keeps a
// concurrent symlink replacement from redirecting creation or removal.
func openDirectories(root, dir string, create bool) (*os.File, error) {
	rel, err := filepath.Rel(root, dir)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, fmt.Errorf("path outside storage: %s", dir)
	}
	flags := unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC | unix.O_RDONLY
	parent, err := os.OpenFile(root, flags, 0)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return parent, nil
	}
	for name := range strings.SplitSeq(rel, "/") {
		fd := int(parent.Fd())
		next, e := unix.Openat(fd, name, flags, 0)
		if errors.Is(e, unix.ENOENT) && create {
			if e = unix.Mkdirat(fd, name, 0700); e == nil || errors.Is(e, unix.EEXIST) {
				next, e = unix.Openat(fd, name, flags, 0)
			}
		}
		path := filepath.Join(parent.Name(), name)
		if e == nil {
			// A successful open alone is ambiguous on case-folding volumes.
			names, readErr := parent.Readdirnames(-1)
			if readErr != nil || !slices.Contains(names, name) {
				unix.Close(next)
				e = errors.Join(readErr, fmt.Errorf("ambiguous storage path %q", path))
			}
		}
		parent.Close()
		if e != nil {
			return nil, &os.PathError{Op: "open directory", Path: path, Err: e}
		}
		parent = os.NewFile(uintptr(next), path)
	}
	return parent, nil
}

func exactDirectories(root, dir string, create bool) error {
	f, err := openDirectories(root, dir, create)
	if !create && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// moveSlot always moves the parent of the link target. No writer following
// an old worktree link can create a payload in an empty public slot.
func moveSlot(root, from, to string) error {
	src, err := openDirectories(root, filepath.Dir(from), false)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := openDirectories(root, filepath.Dir(to), false)
	if err != nil {
		return err
	}
	defer dst.Close()
	if err := filesystem.MoveNewAt(int(src.Fd()), filepath.Base(from), int(dst.Fd()), filepath.Base(to)); err != nil {
		return &os.LinkError{Op: "move entry", Old: from, New: to, Err: err}
	}
	return nil
}
