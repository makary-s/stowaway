package worktree

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/filesystem"
)

// BrokenStore only recognizes the exact target of a managed link. A missing
// directory (including an unmounted store) is not evidence that a file was deleted.
func (p *Tree) BrokenStore(key string) (string, error) {
	path, info, err := p.Inspect(key)
	if err != nil || info == nil || info.Mode()&os.ModeSymlink == 0 {
		return "", err
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	// Stowaway writes absolute paths. Resolving a foreign relative link
	// or collapsing ".." through an alias could identify a different file.
	if !filepath.IsAbs(target) || filepath.Clean(target) != target {
		return "", nil
	}
	if p.Storage.MergeNeeded() {
		if owner, err := p.Storage.SnapshotOwner(target, key); err != nil || owner != "" {
			return "", err
		}
	}
	target, err = p.Storage.CanonicalTarget(target)
	if err != nil {
		return "", err
	}
	for _, name := range p.Storage.StoreNames() {
		dir, err := p.Storage.StoreDir(name)
		if err != nil {
			return "", err
		}
		if !slices.ContainsFunc(p.Storage.ProjectIDs(), func(id string) bool { return target == filepath.Join(dir, id, key) }) {
			continue
		}
		parent := filepath.Dir(target)
		if err := filesystem.CheckDirectories(p.Directory, parent); err != nil {
			return "", err
		}
		if _, err := os.Stat(parent); err != nil {
			return "", fmt.Errorf("Cannot check storage for %s. Verify the store is mounted: %w", key, err)
		}
		_, err = os.Lstat(target)
		if errors.Is(err, fs.ErrNotExist) {
			return name, nil
		}
		return "", err
	}
	return p.Storage.BrokenDirectoryOwner(target, key)
}

// Forget leaves the snapshot's parent directory in place. Only inspect the
// corresponding working directories, never walk the entire working copy.
func (p *Tree) BrokenLinks() (map[string]string, error) {
	broken := map[string]string{}
	seen := map[string]bool{}
	for _, name := range p.Storage.StoreNames() {
		keys, err := p.Storage.MissingDirectoryKeys(name)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			if p.Paths.Check(key) != nil {
				continue
			}
			parent := filepath.Dir(filepath.Join(p.Root, key))
			if blocked, err := filesystem.BlockedDirectory(p.Root, parent); err != nil {
				return nil, err
			} else if blocked != "" {
				continue
			}
			owner, err := p.BrokenStore(key)
			if err != nil {
				return nil, err
			}
			if owner == name {
				broken[key] = owner
			}
		}
		dir, err := p.Storage.StoreDir(name)
		if err != nil {
			return nil, err
		}
		for _, project := range p.Storage.ProjectIDs() {
			base := filepath.Join(dir, project)
			scope := filepath.Join(base, p.Scope)
			if blocked, err := filesystem.BlockedDirectory(dir, scope); err != nil {
				return nil, err
			} else if blocked != "" {
				continue
			}
			err = filepath.WalkDir(scope, func(path string, d fs.DirEntry, err error) error {
				if path == scope && errors.Is(err, fs.ErrNotExist) {
					return nil
				}
				if err != nil {
					return err
				}
				if !d.IsDir() {
					return nil
				}
				rel, err := filepath.Rel(base, path)
				if err != nil {
					return err
				}
				if p.Paths.Check(rel) != nil {
					return fs.SkipDir
				}
				if seen[rel] {
					return nil
				}
				seen[rel] = true
				work := filepath.Join(p.Root, rel)
				if blocked, err := filesystem.BlockedDirectory(p.Root, work); err != nil {
					return err
				} else if blocked != "" {
					return fs.SkipDir
				}
				entries, err := os.ReadDir(work)
				if errors.Is(err, fs.ErrNotExist) {
					return fs.SkipDir
				}
				if err != nil {
					return err
				}
				for _, entry := range entries {
					if entry.Type()&os.ModeSymlink == 0 || p.Paths.Protects(entry.Name()) {
						continue
					}
					key := filepath.Join(rel, entry.Name())
					owner, err := p.BrokenStore(key)
					if err != nil {
						return err
					}
					if owner != "" {
						broken[key] = owner
					}
				}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return broken, nil
}
