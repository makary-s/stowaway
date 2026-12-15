package worktree

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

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
	name, physical, _, err := p.Storage.LinkTarget(target, key)
	if err != nil || name == "" {
		return "", err
	}
	if _, err := os.Stat(filepath.Dir(physical)); err != nil {
		// Re-sharing a forgotten folder restores its content, but not the
		// redirect used by old individual links.
		if errors.Is(err, fs.ErrNotExist) {
			recorded, e := p.Storage.HasRecordedAncestor(name, key)
			if e != nil {
				return "", e
			}
			if recorded {
				return name, nil
			}
		}
		return "", fmt.Errorf("Cannot check storage for %s. Verify the store is mounted: %w", key, err)
	}
	_, err = os.Lstat(physical)
	if errors.Is(err, fs.ErrNotExist) {
		return name, nil
	}
	return "", err
}

func (p *Tree) BrokenDirectory(key string) (bool, error) {
	target, err := os.Readlink(filepath.Join(p.Root, key))
	if err != nil {
		return false, err
	}
	_, _, tree, err := p.Storage.LinkTarget(target, key)
	return tree, err
}

// Forget leaves the snapshot's parent directory in place. Only inspect the
// corresponding working directories, never walk the entire working copy.
func (p *Tree) BrokenLinks() (map[string]string, error) {
	broken := map[string]string{}
	seen := map[string]bool{}
	for _, name := range p.Storage.StoreNames() {
		dir, err := p.Storage.StoreDir(name)
		if err != nil {
			return nil, err
		}
		forgotten, err := p.Storage.ForgottenDirectories(name)
		if err != nil {
			return nil, err
		}
		for _, key := range forgotten {
			if (p.Scope != "" && !strings.HasPrefix(key, p.Scope+"/")) || p.Paths.Check(key) != nil {
				continue
			}
			if blocked, err := filesystem.BlockedDirectory(p.Root, filepath.Dir(filepath.Join(p.Root, key))); err != nil {
				return nil, err
			} else if blocked != "" {
				continue
			}
			if owner, err := p.BrokenStore(key); err != nil {
				return nil, err
			} else if owner != "" {
				broken[key] = owner
			}
		}
		for _, project := range p.Storage.ProjectIDs() {
			base := filepath.Join(dir, project, "files")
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
				if rel != "." {
					if managed, err := p.Storage.IsDirectory(name, rel); err != nil {
						return err
					} else if managed {
						// EDGE_CASE: Deleted files after --merge can leave old links discoverable only by explicit path.
						// Storage no longer lists them, and detached working trees may contain unreadable private folders.
						return fs.SkipDir
					}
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
