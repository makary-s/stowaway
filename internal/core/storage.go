package core

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/sys/unix"
)

type Snapshot struct {
	Data []byte
	Mode os.FileMode
	Hash string
	Tree map[string]Snapshot
	Link string
}

func NewSnapshot(data []byte, mode os.FileMode) Snapshot {
	h := sha256.New()
	fmt.Fprintf(h, "file:%03o:", mode.Perm())
	h.Write(data)
	return Snapshot{Data: data, Mode: mode.Perm(), Hash: fmt.Sprintf("%x", h.Sum(nil))}
}

func LinkSnapshot(target string) Snapshot {
	hash := sha256.Sum256([]byte("link:" + target))
	return Snapshot{Link: target, Mode: os.ModeSymlink, Hash: fmt.Sprintf("%x", hash)}
}

func UUID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}

const dirFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC

// Darwin's system aliases also occur in paths returned by os.TempDir.
func systemPath(abs string) string {
	if runtime.GOOS == "darwin" {
		first, _, _ := strings.Cut(strings.TrimPrefix(abs, "/"), "/")
		if first == "tmp" || first == "var" || first == "etc" {
			return "/private" + abs
		}
	}
	return abs
}

// Pin every directory before descending, including the service root itself.
func openDir(path string, create bool) (int, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return -1, err
	}
	abs = systemPath(abs)
	fd, err := unix.Open("/", dirFlags, 0)
	if err != nil {
		return -1, err
	}
	return descend(fd, abs[1:], create)
}

// Takes ownership of fd on both success and failure.
func descend(fd int, relative string, create bool) (int, error) {
	for _, part := range strings.Split(relative, "/") {
		if part == "" {
			continue
		}
		next, e := unix.Openat(fd, part, dirFlags, 0)
		if create && errors.Is(e, unix.ENOENT) {
			e = unix.Mkdirat(fd, part, 0700)
			if e == nil || errors.Is(e, unix.EEXIST) {
				next, e = unix.Openat(fd, part, dirFlags, 0)
			}
		}
		unix.Close(fd)
		if e != nil {
			return -1, &os.PathError{Op: "open directory", Path: relative, Err: e}
		}
		fd = next
	}
	return fd, nil
}

func Lock(root string) (func(), error) {
	fd, err := openDir(root, true)
	if err != nil {
		return nil, err
	}
	if err = unix.Flock(fd, unix.LOCK_EX); err != nil {
		unix.Close(fd)
		return nil, err
	}
	return func() { unix.Close(fd) }, nil
}

func parentDir(root, key string, create bool) (int, error) {
	if !fs.ValidPath(key) || key == "." {
		return -1, fmt.Errorf("invalid file path %q", key)
	}
	return openDir(filepath.Join(root, filepath.Dir(key)), create)
}

func Read(root, key string) (Snapshot, error) {
	return readPath(root, key, readAt)
}

func ReadEntry(root, key string) (Snapshot, error) {
	return readPath(root, key, readEntryAt)
}

func readPath(root, key string, read func(int, string) (Snapshot, error)) (Snapshot, error) {
	dir, err := parentDir(root, key, false)
	if errors.Is(err, unix.ENOENT) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	defer unix.Close(dir)
	return read(dir, filepath.Base(key))
}

func readEntryAt(dir int, name string) (Snapshot, error) {
	entry, err := readAt(dir, name)
	if e, ok := err.(*os.PathError); !ok || (e.Err != unix.ELOOP && e.Err != unix.EMLINK) {
		return entry, err
	}
	// Compare literal link targets even when their destinations no longer exist.
	for size := 256; ; size *= 2 {
		buf := make([]byte, size)
		n, err := unix.Readlinkat(dir, name, buf)
		if err != nil {
			return Snapshot{}, &os.PathError{Op: "readlink", Path: name, Err: err}
		}
		if n < len(buf) {
			return LinkSnapshot(string(buf[:n])), nil
		}
	}
}

func readAt(dir int, name string) (Snapshot, error) {
	return readSnapshotAt(dir, name, true)
}
func readSnapshotAt(dir int, name string, allowDirectory bool) (Snapshot, error) {
	fd, err := unix.Openat(dir, name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.ENOENT) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, &os.PathError{Op: "open", Path: name, Err: err}
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return Snapshot{}, err
	}
	if allowDirectory && info.Mode() == os.ModeDir|info.Mode().Perm() {
		return readTree(f, info.Mode())
	}
	if info.Mode() != info.Mode().Perm() {
		return Snapshot{}, fmt.Errorf("unsupported file type or permissions: %s", name)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return Snapshot{}, err
	}
	return NewSnapshot(data, info.Mode()), nil
}

var errAfterInstall = errors.New("entry already changed")

func replacementDir(root, key string, create bool, check func() error) (int, error) {
	if check == nil {
		return parentDir(root, key, create)
	}
	if !fs.ValidPath(key) || key == "." {
		return -1, fmt.Errorf("invalid file path %q", key)
	}
	// Pin the mount before querying the provider. Unmounting cannot redirect
	// subsequent mkdirat or renameat calls into the underlying directory.
	fd, err := openDir(root, false)
	if err != nil {
		return -1, err
	}
	if err = check(); err == nil {
		err = sameDirectory(fd, root)
	}
	if err != nil {
		unix.Close(fd)
		return -1, err
	}
	return descend(fd, filepath.Dir(key), create)
}

func sameDirectory(fd int, path string) error {
	var pinned, current unix.Stat_t
	if err := unix.Fstat(fd, &pinned); err != nil {
		return err
	}
	if err := unix.Lstat(path, &current); err != nil {
		return err
	}
	if pinned.Dev != current.Dev || pinned.Ino != current.Ino {
		return fmt.Errorf("directory changed during operation: %s", path)
	}
	return nil
}

func Replace(root, key string, old, next Snapshot) error {
	return ReplaceChecked(root, key, old, next, nil)
}

func ReplaceChecked(root, key string, old, next Snapshot, check func() error) error {
	if next.Hash == "" || next.Mode.IsDir() != (next.Tree != nil) || (next.Mode == os.ModeSymlink) != (next.Link != "") {
		return fmt.Errorf("invalid replacement for %s", key)
	}
	return updateEntry(root, key, old, next, check)
}

func RemoveChecked(root, key string, old Snapshot, check func() error) error {
	if old.Hash == "" {
		return fmt.Errorf("cannot remove %s without an expected version", key)
	}
	return updateEntry(root, key, old, Snapshot{}, check)
}

func updateEntry(root, key string, old, next Snapshot, check func() error) error {
	dir, err := replacementDir(root, key, old.Hash == "", check)
	if err != nil {
		return err
	}
	defer unix.Close(dir)
	id, err := UUID()
	if err != nil {
		return err
	}
	tmp := ".stowaway-" + id
	if err = unix.Mkdirat(dir, tmp, 0700); err != nil {
		return err
	}
	defer unix.Unlinkat(dir, tmp, unix.AT_REMOVEDIR)
	stage, err := unix.Openat(dir, tmp, dirFlags, 0)
	if err != nil {
		return err
	}
	defer unix.Close(stage)
	const entry = "entry"
	discard := next.Hash != ""
	defer func() {
		if discard {
			removeAt(stage, entry, next.Mode.IsDir())
		}
	}()
	if next.Hash != "" {
		if err := stageSnapshot(stage, entry, next); err != nil {
			return err
		}
		prepared, err := readEntryAt(stage, entry)
		if err != nil {
			return err
		}
		if prepared.Hash != next.Hash {
			return fmt.Errorf("invalid replacement for %s", key)
		}
	}
	name := filepath.Base(key)
	if check != nil {
		if err = check(); err != nil {
			return err
		}
	}
	current, err := readEntryAt(dir, name)
	if err != nil {
		return err
	}
	if current.Hash != old.Hash {
		return fmt.Errorf("%s changed before update", key)
	}
	if err = sameDirectory(dir, filepath.Join(root, filepath.Dir(key))); err != nil {
		return err
	}
	if next.Hash == "" {
		// Move to an unoccupied private name before validating the removed version.
		err = installAt(dir, name, stage, entry, true)
	} else {
		err = installAt(stage, entry, dir, name, old.Hash == "")
	}
	if err != nil {
		return fmt.Errorf("update %s: %w", key, err)
	}
	// An editor can still win the race between reading and moving the entry.
	discard = false
	// A missing parent after removal would otherwise look like a verified deletion.
	if err = sameDirectory(dir, filepath.Join(root, filepath.Dir(key))); err != nil {
		return errors.Join(errAfterInstall, fmt.Errorf("%w (staging directory %s)", err, tmp))
	}
	if err := verifyInstall(root, key, tmp, stage, old, next); err != nil {
		return errors.Join(errAfterInstall, err)
	}
	return nil
}

func verifyInstall(root, key, tmp string, stage int, old, next Snapshot) error {
	installed, err := ReadEntry(root, key)
	changed := err != nil || installed.Hash != next.Hash
	if old.Hash == "" {
		if changed {
			return fmt.Errorf("%s changed immediately after creation", key)
		}
		return nil
	}
	backup := filepath.Join(root, filepath.Dir(key), tmp, "entry")
	displaced, err := readEntryAt(stage, "entry")
	if changed || err != nil || displaced.Hash != old.Hash {
		return fmt.Errorf("%s changed concurrently, check displaced version at %s", key, backup)
	}
	if err := removeAt(stage, "entry", displaced.Mode.IsDir()); err != nil {
		return fmt.Errorf("%s updated, cannot remove %s: %w", key, backup, err)
	}
	return nil
}

func writeFileAt(dir int, name string, next Snapshot) error {
	fd, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	f := os.NewFile(uintptr(fd), name)
	if _, err = f.Write(next.Data); err == nil {
		err = f.Chmod(next.Mode.Perm())
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return nil
}
