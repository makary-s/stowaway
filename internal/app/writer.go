package app

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func (p *project) lock() (*os.File, error) {
	if err := checkDirectories(p.directory, p.meta); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(p.meta, 0700); err != nil {
		return nil, err
	}
	// Removing the file could leave two writers holding locks on different inodes.
	path := filepath.Join(p.meta, "writer.lock")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0600)
	if errors.Is(err, unix.EISDIR) {
		return nil, fmt.Errorf("Legacy lock directory at %s. Check for a running legacy writer before removing it.", path)
	}
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("invalid lock file %s", path)
	}
	if err == nil {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	}
	if err != nil {
		f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.New("Storage is locked by another writer.")
		}
		return nil, err
	}
	return f, nil
}

func checkedPath(root, key string, create bool) (string, error) {
	if err := validKey(key); err != nil {
		return "", err
	}
	path := filepath.Join(root, key)
	dir := filepath.Dir(path)
	if err := checkDirectories(root, dir); err != nil {
		return "", err
	}
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
	}
	return path, nil
}

func snapshotPath(p *project, store, key string, create bool) (string, error) {
	dir, err := p.storeDir(store)
	if err != nil {
		return "", err
	}
	if err = validKey(key); err != nil {
		return "", err
	}
	return checkedPath(dir, filepath.Join(p.project, key), create)
}

func requireFile(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("Expected an ordinary file: %s", path)
	}
	return nil
}

func openRegular(path string) (*os.File, os.FileInfo, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = fmt.Errorf("expected a regular file: %s", path)
	}
	if err != nil {
		f.Close()
		return nil, nil, err
	}
	return f, info, nil
}

func identical(a, b string) (bool, error) {
	x, xi, err := openRegular(a)
	if err != nil {
		return false, err
	}
	defer x.Close()
	y, yi, err := openRegular(b)
	if err != nil {
		return false, err
	}
	defer y.Close()
	if xi.Size() != yi.Size() {
		return false, nil
	}
	var left, right [16384]byte
	for {
		n, e := io.ReadFull(x, left[:])
		m, f := io.ReadFull(y, right[:])
		if e != nil && e != io.EOF && e != io.ErrUnexpectedEOF {
			return false, e
		}
		if f != nil && f != io.EOF && f != io.ErrUnexpectedEOF {
			return false, f
		}
		if n != m || !bytes.Equal(left[:n], right[:m]) {
			return false, nil
		}
		if e != nil {
			return true, nil
		}
	}
}

// Only the fully written copy is published at a user-visible path.
func copyNew(src, dst string) error {
	in, info, err := openRegular(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Chmod(info.Mode().Perm())
	}
	return errors.Join(err, out.Close())
}

func pointsTo(path, target string) bool {
	v, err := os.Readlink(path)
	return err == nil && v == target
}

func materialize(snap, work, previous string) error {
	return install(work, func(path string) error { return copyNew(snap, path) }, func(path string) bool { return pointsTo(path, previous) }, previous == "")
}
func replaceLink(path, previous, next string) error {
	return installLink(path, next, func(old string) bool { return pointsTo(old, previous) })
}
func installLink(work, snap string, matches func(string) bool) error {
	return install(work, func(path string) error { return os.Symlink(snap, path) }, matches, false)
}

func connectFile(work, snap string) error {
	equal, err := identical(work, snap)
	if err != nil {
		return err
	}
	if !equal {
		return fmt.Errorf("File differs from its snapshot: %s", work)
	}
	return installLink(work, snap, func(path string) bool { ok, _ := identical(path, snap); return ok })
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
