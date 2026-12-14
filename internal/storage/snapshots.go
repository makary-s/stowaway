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

func (p *Catalog) Keys(name string) ([]string, error) {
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
	keys, err := p.DirectoryKeys(name)
	if err != nil {
		return nil, err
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
	if live, err := p.IsDirectory(store, key); err != nil {
		return "", err
	} else if live {
		return filepath.Join(p.directorySlot(p.ids[store], key), "content"), nil
	}
	if create {
		if err := p.CheckFile(key); err != nil {
			return "", err
		}
	}
	return filesystem.CheckedPath(dir, filepath.Join(p.project, key), create)
}

func (p *Catalog) SnapshotOwner(normalized, key string) (string, error) {
	for id, name := range p.names {
		if normalized == filepath.Join(p.directorySlot(id, key), "content") {
			if live, err := p.IsDirectory(name, key); err != nil {
				return "", err
			} else if live {
				return name, nil
			}
			return "", nil
		}
		if normalized != filepath.Join(p.directory, id, p.project, key) {
			continue
		}
		if err := filesystem.CheckDirectories(p.directory, filepath.Dir(normalized)); err != nil {
			return "", err
		}
		snapshot, err := filesystem.Entry(normalized)
		if err != nil {
			return "", err
		}
		if snapshot != nil && snapshot.Mode().IsRegular() {
			return name, nil
		}
	}
	return "", nil
}
