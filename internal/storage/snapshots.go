package storage

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/filesystem"
)

// A preflight sees the union without creating files or changing old targets.
func (p *Catalog) collectKeys(read func(*Catalog) ([]string, error)) ([]string, error) {
	keys, err := read(p)
	if err != nil || p.other == nil {
		return keys, err
	}
	more, err := read(p.other)
	if err != nil {
		return nil, err
	}
	keys = append(keys, more...)
	slices.Sort(keys)
	return slices.Compact(keys), nil
}

func (p *Catalog) Keys(name string) ([]string, error) {
	keys, _, err := p.KeysWithDirectories(name)
	return keys, err
}

// KeysWithDirectories returns all snapshots and the sorted subset shared as trees.
func (p *Catalog) KeysWithDirectories(name string) ([]string, []string, error) {
	dirs, err := p.DirectoryKeys(name)
	if err != nil {
		return nil, nil, err
	}
	keys, err := p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.fileKeys(name)
	})
	if err != nil {
		return nil, nil, err
	}
	keys = append(keys, dirs...)
	slices.Sort(keys)
	return slices.Compact(keys), dirs, nil
}

func (p *Catalog) fileKeys(name string) ([]string, error) {
	store, err := p.StoreDir(name)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(store, p.project, "files")
	if err := filesystem.CheckDirectories(store, base); err != nil {
		return nil, err
	}
	prefix := filepath.Join(base, p.scope)
	blocked, err := filesystem.BlockedDirectory(base, prefix)
	if err != nil {
		return nil, err
	}
	var keys []string
	if p.scope != "" {
		if owner, err := p.directoryAtOrAbove(p.scope); err != nil || owner != "" {
			return keys, err
		}
	}
	if blocked != "" {
		// A file in another store can occupy the path of a working directory.
		info, err := os.Lstat(blocked)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Expected a snapshot directory: %s", blocked)
		}
	} else {
		err = filepath.WalkDir(prefix, func(path string, d fs.DirEntry, err error) error {
			if path == prefix && os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.Type()&os.ModeSymlink != 0 {
				key, err := filepath.Rel(base, path)
				if err != nil {
					return err
				}
				return checkRedirect(filepath.Dir(base), key)
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("Unexpected non-regular snapshot: %s", path)
			}
			key, err := filepath.Rel(base, path)
			if err != nil {
				return err
			}
			keys = append(keys, key)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return keys, nil
}

func (p *Catalog) SnapshotPath(store, key string, create bool) (string, error) {
	dir, err := p.StoreDir(store)
	if err != nil {
		return "", err
	}
	if err = filesystem.ValidKey(key); err != nil {
		return "", err
	}
	if path, err := p.liveDirectory(store, key); err != nil || path != "" {
		return path, err
	}
	if !create {
		if parent, err := p.DirectoryOwner(key); err != nil {
			return "", err
		} else if parent != "" {
			if root, err := p.liveDirectory(store, parent); err != nil {
				return "", err
			} else if root != "" {
				rel, _ := filepath.Rel(parent, key)
				return filesystem.CheckedPath(root, rel, false)
			}
		}
	}
	if create {
		if err := p.CheckFile(key); err != nil {
			return "", err
		}
	}
	path, err := filesystem.CheckedPath(dir, filepath.Join(p.project, "files", key), create)
	if create || err != nil || p.other == nil {
		return path, err
	}
	if info, err := filesystem.Entry(path); err != nil || info != nil {
		return path, err
	}
	other, err := filesystem.CheckedPath(dir, filepath.Join(p.other.project, "files", key), false)
	if err != nil {
		return "", err
	}
	if info, err := filesystem.Entry(other); err != nil || info != nil {
		return other, err
	}
	return path, nil
}

// LinkTarget checks the exact address written to a worktree and returns
// the physical entry to inspect, including individual links kept by --merge.
func (p *Catalog) LinkTarget(target, key string) (store, path string, tree bool, err error) {
	if !filepath.IsAbs(target) || filepath.Clean(target) != target {
		return "", "", false, nil
	}
	target, err = p.CanonicalTarget(target)
	if err != nil {
		return "", "", false, err
	}
	for id, name := range p.names {
		for _, project := range p.ProjectIDs() {
			root := filepath.Join(p.directory, id, project)
			content := directoryContent(root, key)
			tree = target == content
			if !tree && target != filepath.Join(root, "files", key) {
				continue
			}
			blocked, err := filesystem.BlockedDirectory(p.directory, filepath.Dir(target))
			if err != nil {
				return "", "", false, err
			}
			if blocked != "" {
				parent, err := filepath.Rel(filepath.Join(root, "files"), blocked)
				if err != nil || tree || !filepath.IsLocal(parent) || parent == "." {
					return "", "", false, fmt.Errorf("Invalid storage directory: %s", blocked)
				}
				if err := checkRedirect(root, parent); err != nil {
					return "", "", false, err
				}
				rel, _ := filepath.Rel(blocked, target)
				target, err = filesystem.CheckedPath(directoryContent(root, parent), rel, false)
				if err != nil {
					return "", "", false, err
				}
			}
			if tree {
				if _, _, err := readDirectorySlot(filepath.Dir(target), key); err != nil {
					return "", "", false, err
				}
			}
			return name, target, tree, nil
		}
	}
	return "", "", false, nil
}

func (p *Catalog) SnapshotOwner(target, key string) (string, error) {
	name, path, tree, err := p.LinkTarget(target, key)
	if err != nil || name == "" {
		return "", err
	}
	if p.other != nil {
		path, err = p.SnapshotPath(name, key, false)
		if err != nil {
			return "", err
		}
	}
	info, err := filesystem.Entry(path)
	if err != nil || info == nil {
		return "", err
	}
	if tree && info.IsDir() || !tree && info.Mode().IsRegular() {
		return name, nil
	}
	return "", nil
}
