package core

import (
	"crypto/sha256"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"

	"golang.org/x/sys/unix"
)

func readTree(dir *os.File, mode os.FileMode) (Snapshot, error) {
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return Snapshot{}, err
	}
	slices.Sort(names)
	tree := make(map[string]Snapshot)
	h := sha256.New()
	fmt.Fprintf(h, "dir:%03o:", mode.Perm())
	for _, name := range names {
		lower := strings.ToLower(name)
		if !fs.ValidPath(name) || lower == ".git" || lower == ".arc" || lower == ".stowaway" || (strings.HasPrefix(lower, ".stowaway-") && len(lower) == len(".stowaway-")+36) || strings.EqualFold(dir.Name(), ".cache") && lower == "stowaway" {
			return Snapshot{}, fmt.Errorf("unsafe tree entry %q", name)
		}
		child, err := readAt(int(dir.Fd()), name)
		if err != nil {
			return Snapshot{}, fmt.Errorf("%s: %w", name, err)
		}
		if child.Hash == "" {
			return Snapshot{}, fmt.Errorf("entry %q disappeared while reading tree", name)
		}
		fmt.Fprintf(h, "%d:%s:%s", len(name), name, child.Hash)
		for sub, entry := range child.Tree {
			tree[name+"/"+sub] = entry
		}
		child.Tree = nil
		tree[name] = child
	}
	return Snapshot{Mode: mode, Hash: fmt.Sprintf("%x", h.Sum(nil)), Tree: tree}, nil
}

func stageSnapshot(dir int, name string, next Snapshot) error {
	if next.Link != "" {
		return unix.Symlinkat(next.Link, dir, name)
	}
	if next.Tree == nil {
		return writeFileAt(dir, name, next)
	}
	children := make(map[string][]string)
	for key := range next.Tree {
		if !fs.ValidPath(key) || key == "." {
			return fmt.Errorf("invalid tree path %q", key)
		}
		parent := path.Dir(key)
		if parent != "." && !next.Tree[parent].Mode.IsDir() {
			return fmt.Errorf("missing tree parent %q", parent)
		}
		children[parent] = append(children[parent], key)
	}
	var writeDir func(int, string, string, os.FileMode) error
	writeDir = func(parent int, name, key string, mode os.FileMode) error {
		if err := unix.Mkdirat(parent, name, 0700); err != nil {
			return err
		}
		fd, err := unix.Openat(parent, name, dirFlags, 0)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		for _, sub := range children[key] {
			entry := next.Tree[sub]
			if entry.Mode.IsDir() {
				err = writeDir(fd, path.Base(sub), sub, entry.Mode)
			} else {
				err = writeFileAt(fd, path.Base(sub), entry)
			}
			if err != nil {
				return fmt.Errorf("%s: %w", sub, err)
			}
		}
		// A read-only directory must remain writable until all children exist.
		return unix.Fchmod(fd, uint32(mode.Perm()))
	}
	return writeDir(dir, name, ".", next.Mode)
}

// Only descend through pinned directory descriptors, including during cleanup.
func removeAt(parent int, name string, directory bool) error {
	if !directory {
		return unix.Unlinkat(parent, name, 0)
	}
	fd, err := unix.Openat(parent, name, dirFlags, 0)
	if err != nil {
		return err
	}
	dir := os.NewFile(uintptr(fd), name)
	defer dir.Close()
	if err = dir.Chmod(0700); err != nil {
		return err
	}
	entries, err := dir.ReadDir(-1)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err = removeAt(fd, entry.Name(), entry.IsDir()); err != nil {
			return err
		}
	}
	return unix.Unlinkat(parent, name, unix.AT_REMOVEDIR)
}

func changedEntries(shared, local Snapshot) []string {
	keys := slices.Collect(maps.Keys(shared.Tree))
	for key := range local.Tree {
		if _, ok := shared.Tree[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return slices.DeleteFunc(keys, func(key string) bool {
		a, was := shared.Tree[key]
		z, now := local.Tree[key]
		return was && now && a.Mode == z.Mode && (a.Mode.IsDir() || a.Hash == z.Hash)
	})
}

func TreeDiff(shared, local Snapshot) string {
	var b strings.Builder
	if shared.Mode != local.Mode {
		fmt.Fprintf(&b, "~ . (%s -> %s)\n", shared.Mode, local.Mode)
	}
	for _, key := range changedEntries(shared, local) {
		_, was := shared.Tree[key]
		_, now := local.Tree[key]
		switch {
		case !was:
			fmt.Fprintf(&b, "+ %s\n", key)
		case !now:
			fmt.Fprintf(&b, "- %s\n", key)
		default:
			fmt.Fprintf(&b, "~ %s\n", key)
		}
	}
	return b.String()
}
