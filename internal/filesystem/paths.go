package filesystem

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

func Entry(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return info, err
}

// Resolve symlink aliases in the existing prefix, even for a new store.
func Canonical(path string) (string, error) {
	// Preserve ".." until the filesystem has resolved preceding symlinks.
	if trimmed := strings.TrimRight(path, "/"); trimmed != "" {
		path = trimmed
	}
	info, err := Entry(path)
	if err != nil {
		return "", err
	}
	if info != nil {
		return filepath.EvalSymlinks(path)
	}
	dir, name := filepath.Split(path)
	if name == ".." {
		return "", &os.PathError{Op: "resolve", Path: path, Err: os.ErrNotExist}
	}
	if dir == "" {
		return name, nil
	}
	parent, err := Canonical(dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, name), nil
}

func ValidKey(key string) error {
	if !fs.ValidPath(key) || key == "." || strings.ContainsRune(key, 0) {
		return fmt.Errorf("Invalid relative path: %s", key)
	}
	return nil
}

func BlockedDirectory(base, dir string) (string, error) {
	sub, err := filepath.Rel(base, dir)
	if err != nil || !filepath.IsLocal(sub) {
		return "", fmt.Errorf("Path escapes %s", base)
	}
	current := base
	for {
		info, err := Entry(current)
		if err != nil || info == nil {
			return "", err
		}
		if !info.IsDir() {
			return current, nil
		}
		if sub == "." || sub == "" {
			return "", nil
		}
		var part string
		part, sub, _ = strings.Cut(sub, "/")
		current = filepath.Join(current, part)
	}
}

func CheckDirectories(base, dir string) error {
	path, err := BlockedDirectory(base, dir)
	if path != "" {
		return fmt.Errorf("Expected a directory: %s", path)
	}
	return err
}

func CheckedPath(root, key string, create bool) (string, error) {
	if err := ValidKey(key); err != nil {
		return "", err
	}
	path := filepath.Join(root, key)
	dir := filepath.Dir(path)
	if err := CheckDirectories(root, dir); err != nil {
		return "", err
	}
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", err
		}
	}
	return path, nil
}
