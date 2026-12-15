package storage

import (
	"fmt"
	"io/fs"
	"maps"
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
	return p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.keys(name)
	})
}

func (p *Catalog) keys(name string) ([]string, error) {
	store, err := p.StoreDir(name)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(store, p.project)
	if err := filesystem.CheckDirectories(store, base); err != nil {
		return nil, err
	}
	prefix := filepath.Join(base, p.scope)
	blocked, err := filesystem.BlockedDirectory(base, prefix)
	if err != nil {
		return nil, err
	}
	keys, err := p.directoryKeys(name, p.scope)
	if err != nil {
		return nil, err
	}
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
		directoryCount := len(keys)
		err = filepath.WalkDir(prefix, func(path string, d fs.DirEntry, err error) error {
			if path == prefix && os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.IsDir() {
				key, err := filepath.Rel(base, path)
				if err != nil {
					return err
				}
				if _, ok := slices.BinarySearch(keys[:directoryCount], key); ok {
					return filepath.SkipDir
				}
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
	slices.Sort(keys)
	return keys, nil
}

func (p *Catalog) AllKeys() ([]string, error) {
	set := map[string]bool{}
	for _, name := range p.StoreNames() {
		keys, err := p.Keys(name)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			set[k] = true
		}
	}
	return slices.Sorted(maps.Keys(set)), nil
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
	if create {
		if err := p.CheckFile(key); err != nil {
			return "", err
		}
	}
	path, err := filesystem.CheckedPath(dir, filepath.Join(p.project, key), create)
	if create || err != nil || p.other == nil {
		return path, err
	}
	if info, err := filesystem.Entry(path); err != nil || info != nil {
		return path, err
	}
	other, err := filesystem.CheckedPath(dir, filepath.Join(p.other.project, key), false)
	if err != nil {
		return "", err
	}
	if info, err := filesystem.Entry(other); err != nil || info != nil {
		return other, err
	}
	return path, nil
}

func (p *Catalog) SnapshotOwner(normalized, key string) (string, error) {
	if !filepath.IsAbs(normalized) || filepath.Clean(normalized) != normalized {
		return "", nil
	}
	normalized, err := p.CanonicalTarget(normalized)
	if err != nil {
		return "", err
	}
	for id, name := range p.names {
		if normalized != filepath.Join(p.directory, id, p.project, key) &&
			(p.other == nil || normalized != filepath.Join(p.directory, id, p.other.project, key)) {
			continue
		}
		if err := filesystem.CheckDirectories(p.directory, filepath.Dir(normalized)); err != nil {
			return "", err
		}
		if p.other != nil {
			normalized, err = p.SnapshotPath(name, key, false)
			if err != nil {
				return "", err
			}
		}
		snapshot, err := filesystem.Entry(normalized)
		if err != nil {
			return "", err
		}
		if snapshot != nil && snapshot.IsDir() {
			if path, err := p.liveDirectory(name, key); err != nil {
				return "", err
			} else if path == normalized {
				return name, nil
			}
		}
		if snapshot != nil && snapshot.Mode().IsRegular() {
			return name, nil
		}
	}
	return "", nil
}
