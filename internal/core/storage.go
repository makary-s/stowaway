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
}

func NewSnapshot(data []byte, mode os.FileMode) Snapshot {
	h := sha256.New()
	fmt.Fprintf(h, "file:%03o:", mode.Perm())
	h.Write(data)
	return Snapshot{Data: data, Mode: mode.Perm(), Hash: fmt.Sprintf("%x", h.Sum(nil))}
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

// Pin every directory before descending, including the service root itself.
func openDir(path string, create bool) (int, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return -1, err
	}
	// Darwin's system aliases also occur in paths returned by os.TempDir.
	if runtime.GOOS == "darwin" {
		first, _, _ := strings.Cut(abs[1:], "/")
		if first == "tmp" || first == "var" || first == "etc" {
			abs = "/private" + abs
		}
	}
	fd, err := unix.Open("/", dirFlags, 0)
	if err != nil {
		return -1, err
	}
	for _, part := range strings.Split(abs[1:], "/") {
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
			return -1, &os.PathError{Op: "open directory", Path: abs, Err: e}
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
	dir, err := parentDir(root, key, false)
	if errors.Is(err, unix.ENOENT) {
		return Snapshot{}, nil
	}
	if err != nil {
		return Snapshot{}, err
	}
	defer unix.Close(dir)
	return readAt(dir, filepath.Base(key))
}

func readAt(dir int, name string) (Snapshot, error) {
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
	if info.Mode() != info.Mode().Perm() {
		return Snapshot{}, fmt.Errorf("unsupported file type or permissions: %s", name)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return Snapshot{}, err
	}
	return NewSnapshot(data, info.Mode()), nil
}

var errAfterInstall = errors.New("replacement already installed")

func Replace(root, key string, old, next Snapshot) error {
	if next.Hash == "" || NewSnapshot(next.Data, next.Mode).Hash != next.Hash {
		return fmt.Errorf("invalid replacement for %s", key)
	}
	dir, err := parentDir(root, key, old.Hash == "")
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
	fd, err := unix.Openat(stage, entry, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	discard := true
	defer func() {
		if discard {
			unix.Unlinkat(stage, entry, 0)
		}
	}()
	f := os.NewFile(uintptr(fd), entry)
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
	name := filepath.Base(key)
	current, err := readAt(dir, name)
	if err != nil {
		return err
	}
	if current.Hash != old.Hash {
		return fmt.Errorf("%s changed before replacement", key)
	}
	if err = installAt(stage, entry, dir, name, old.Hash == ""); err != nil {
		return fmt.Errorf("install %s: %w", key, err)
	}
	// An editor can still win the race between readAt and the exchange.
	discard = false
	if err := verifyInstall(root, key, tmp, stage, old, next); err != nil {
		return errors.Join(errAfterInstall, err)
	}
	return nil
}

func verifyInstall(root, key, tmp string, stage int, old, next Snapshot) error {
	installed, err := Read(root, key)
	changed := err != nil || installed.Hash != next.Hash
	if old.Hash == "" {
		if changed {
			return fmt.Errorf("%s changed immediately after creation", key)
		}
		return nil
	}
	backup := filepath.Join(root, filepath.Dir(key), tmp, "entry")
	displaced, err := readAt(stage, "entry")
	if changed || err != nil || displaced.Hash != old.Hash {
		return fmt.Errorf("%s replaced concurrently, check displaced version at %s", key, backup)
	}
	if err := unix.Unlinkat(stage, "entry", 0); err != nil {
		return fmt.Errorf("%s replaced, cannot remove %s: %w", key, backup, err)
	}
	return nil
}
