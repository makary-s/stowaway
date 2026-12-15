package filesystem

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"golang.org/x/sys/unix"
)

var ErrTreeSymlink = errors.New("directory contains a symbolic link")

// TreeVersion fingerprints a directory, including empty directories and permissions.
// For a tree being displaced, allowLinks includes link text, never target contents.
func (policy PathPolicy) TreeVersion(path string, allowLinks bool) (string, error) {
	return treeScan{policy: policy, allowLinks: allowLinks}.scan(path, "")
}

type TreeEntry struct {
	Mode   os.FileMode
	Digest string
}

// TreeEntries returns file digests, link text and the version from the same scan.
func (policy PathPolicy) TreeEntries(path string) (map[string]TreeEntry, string, error) {
	entries := make(map[string]TreeEntry)
	version, err := treeScan{policy: policy, allowLinks: true, entries: entries}.scan(path, "")
	return entries, version, err
}

type treeScan struct {
	policy     PathPolicy
	allowLinks bool
	entries    map[string]TreeEntry
	redirects  map[string]string
	hash       io.Writer
}

// A scan can also produce a private copy while computing the version.
// Open children relative to the parent descriptor so changing a directory
// to a symlink mid-scan cannot redirect reads to another tree.
func (s treeScan) scan(src, dst string) (string, error) {
	root, err := os.OpenFile(src, os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer root.Close()
	hash := sha256.New()
	s.hash = hash
	if err := s.directory(root, ".", dst); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (s treeScan) directory(dir *os.File, key, dst string) error {
	info, err := dir.Stat()
	if err != nil {
		return err
	}
	if dst != "" {
		if err := os.Mkdir(dst, 0700); err != nil {
			return err
		}
	}
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return err
	}
	if s.entries != nil {
		s.entries[key] = TreeEntry{Mode: os.ModeDir | info.Mode().Perm()}
	}
	slices.Sort(names)
	fmt.Fprintf(s.hash, "dir %o %d\n", info.Mode().Perm(), len(names))
	for _, name := range names {
		out := ""
		if dst != "" {
			out = filepath.Join(dst, name)
		}
		fmt.Fprintf(s.hash, "%q\n", name)
		if err := s.child(dir, name, filepath.Join(key, name), out); err != nil {
			return err
		}
	}
	if dst != "" {
		return os.Chmod(dst, info.Mode().Perm())
	}
	return nil
}

func (s treeScan) child(parent *os.File, name, key, dst string) error {
	path := filepath.Join(parent.Name(), name)
	if s.policy.Protects(name) {
		return fmt.Errorf("Cannot share a folder containing %w at %q.", ErrProtected, key)
	}
	fd := int(parent.Fd())
	var stat unix.Stat_t
	if err := unix.Fstatat(fd, name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return &os.PathError{Op: "inspect", Path: path, Err: err}
	}
	flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
	switch stat.Mode & unix.S_IFMT {
	case unix.S_IFLNK:
		if !s.allowLinks && s.redirects[path] == "" {
			return fmt.Errorf("%w: %s", ErrTreeSymlink, path)
		}
		buf := make([]byte, unix.PathMax+1)
		n, err := unix.Readlinkat(fd, name, buf)
		if err != nil {
			return &os.PathError{Op: "readlink", Path: path, Err: err}
		}
		if n == len(buf) {
			return fmt.Errorf("link target too long: %s", path)
		}
		if dst != "" {
			// Project merges copy only the exact redirects checked in their plan.
			if s.redirects[path] != string(buf[:n]) {
				return fmt.Errorf("%w: %s", ErrTreeSymlink, path)
			}
			if err := os.Symlink(string(buf[:n]), dst); err != nil {
				return err
			}
		}
		if s.entries != nil {
			s.entries[key] = TreeEntry{Mode: os.ModeSymlink, Digest: string(buf[:n])}
		}
		fmt.Fprintf(s.hash, "link %q\n", buf[:n])
		return nil
	case unix.S_IFDIR:
		flags |= unix.O_DIRECTORY
	case unix.S_IFREG:
	default:
		return fmt.Errorf("unsupported directory entry: %s", path)
	}
	child, err := unix.Openat(fd, name, flags, 0)
	if err != nil {
		return &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(child), path)
	defer f.Close()
	if flags&unix.O_DIRECTORY != 0 {
		return s.directory(f, key, dst)
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("expected a regular file: %s", path)
	}
	digest := sha256.New()
	if dst != "" {
		if err := copyRegular(io.TeeReader(f, digest), info, dst); err != nil {
			return err
		}
	} else if n, err := io.Copy(digest, f); err != nil {
		return err
	} else if n != info.Size() {
		return fmt.Errorf("file changed while reading %s", path)
	}
	checksum := fmt.Sprintf("%x", digest.Sum(nil))
	fmt.Fprintf(s.hash, "file %o %s\n", info.Mode().Perm(), checksum)
	if s.entries != nil {
		s.entries[key] = TreeEntry{Mode: info.Mode().Perm(), Digest: checksum}
	}
	return nil
}
