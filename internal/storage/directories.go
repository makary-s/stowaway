package storage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

// Directory records distinguish whole snapshots from parent directories
// created for individually shared files. Both use the same snapshot tree.
func (p *Catalog) directoryRoot(id string) string {
	return filepath.Join(p.meta, "directories", id)
}

func (p *Catalog) directorySlot(id, key string) string {
	return filepath.Join(p.directoryRoot(id), p.project, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}

// Keep the path after --forget so status can identify dangling folder links.
// Only a live marker distinguishes a shared tree from a new container at that path.
func (p *Catalog) readDirectorySlot(id, slot string) (key string, live bool, err error) {
	file, _, err := filesystem.OpenRegular(filepath.Join(slot, "path"))
	if err != nil {
		return "", false, err
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return "", false, err
	}
	key = string(data)
	if filesystem.ValidKey(key) != nil || filepath.Base(slot) != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return "", false, fmt.Errorf("Invalid shared directory record: %s", slot)
	}
	if err := filesystem.RequireFile(filepath.Join(slot, "live")); errors.Is(err, os.ErrNotExist) {
		return key, false, nil
	} else if err != nil {
		return "", false, err
	}
	path := filepath.Join(p.directory, id, p.project, key)
	if err := filesystem.CheckDirectories(p.directory, path); err != nil {
		return "", false, err
	}
	info, err := filesystem.Entry(path)
	return key, info != nil, err
}

func (p *Catalog) directoryKeys(name, scope string) ([]string, error) {
	id, ok := p.ids[name]
	if !ok {
		return nil, p.unknownStore(name)
	}
	base := filepath.Join(p.directoryRoot(id), p.project)
	if err := filesystem.CheckDirectories(p.directory, base); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var keys []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".stage-") {
			continue
		}
		if !entry.IsDir() {
			return nil, fmt.Errorf("Expected a shared directory record: %s", filepath.Join(base, entry.Name()))
		}
		key, present, err := p.readDirectorySlot(id, filepath.Join(base, entry.Name()))
		if err != nil {
			return nil, err
		}
		if present && (scope == "" || strings.HasPrefix(key, scope+"/")) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (p *Catalog) DirectoryKeys(name string) ([]string, error) {
	return p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.directoryKeys(name, p.scope)
	})
}

// A forgotten directory leaves a record for status in other working copies.
func (p *Catalog) WasDirectory(name, key string) (bool, error) {
	id, ok := p.ids[name]
	if !ok {
		return false, p.unknownStore(name)
	}
	slot := p.directorySlot(id, key)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
		return false, err
	}
	if info, err := filesystem.Entry(slot); err != nil {
		return false, err
	} else if info != nil {
		_, _, err := p.readDirectorySlot(id, slot)
		return err == nil, err
	}
	if p.other != nil {
		return p.other.WasDirectory(name, key)
	}
	return false, nil
}

func (p *Catalog) IsDirectory(name, key string) (bool, error) {
	path, err := p.liveDirectory(name, key)
	return path != "", err
}

func (p *Catalog) liveDirectory(name, key string) (string, error) {
	id, ok := p.ids[name]
	if !ok {
		return "", p.unknownStore(name)
	}
	slot := p.directorySlot(id, key)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
		return "", err
	}
	if info, err := filesystem.Entry(slot); err != nil {
		return "", err
	} else if info != nil {
		if _, live, err := p.readDirectorySlot(id, slot); err != nil {
			return "", err
		} else if live {
			return filepath.Join(p.directory, id, p.project, key), nil
		}
	}
	if p.other != nil {
		return p.other.liveDirectory(name, key)
	}
	return "", nil
}

// DirectoryOwner finds a strict ancestor, even outside the command's scope.
func (p *Catalog) DirectoryOwner(key string) (string, error) {
	if err := filesystem.ValidKey(key); err != nil {
		return "", err
	}
	return p.directoryAtOrAbove(filepath.Dir(key))
}

func (p *Catalog) directoryAtOrAbove(key string) (string, error) {
	for parent := key; parent != "." && parent != ""; parent = filepath.Dir(parent) {
		for name := range p.ids {
			if found, err := p.IsDirectory(name, parent); err != nil {
				return "", err
			} else if found {
				return parent, nil
			}
		}
	}
	return "", nil
}

func (p *Catalog) CheckFile(key string) error {
	return p.checkOverlap(key, false)
}

// Build the sorted prefix index once per batch. Reload clears it under the
// writer lock. Publishing a new directory also invalidates the affected store.
func (p *Catalog) directoryConflict(name, key string, directory bool) (string, error) {
	if p.directoryIndex == nil {
		p.directoryIndex = make(map[string][]string)
	}
	keys, ok := p.directoryIndex[name]
	if !ok {
		var err error
		keys, err = p.directoryKeys(name, "")
		if err != nil {
			return "", err
		}
		p.directoryIndex[name] = keys
	}
	if !directory {
		if _, found := slices.BinarySearch(keys, key); found {
			return key, nil
		}
	}
	if i, _ := slices.BinarySearch(keys, key+"/"); i < len(keys) && strings.HasPrefix(keys[i], key+"/") {
		return keys[i], nil
	}
	return "", nil
}

// An independent object must not hide objects in this store or another
// store. A directory can have a separate version at the same key in each.
func (p *Catalog) checkOverlap(key string, directory bool) error {
	if p.other != nil {
		if err := p.other.checkOverlap(key, directory); err != nil {
			return err
		}
	}
	if parent, err := p.DirectoryOwner(key); err != nil {
		return err
	} else if parent != "" {
		return fmt.Errorf("%s is already shared through %s/", key, parent)
	}
	for _, name := range p.StoreNames() {
		if k, err := p.directoryConflict(name, key, directory); err != nil {
			return err
		} else if k != "" {
			return fmt.Errorf("Cannot share %s. Review the shared directory %s/ in %s.", key, k, name)
		}
		if !directory {
			continue
		}
		store, err := p.StoreDir(name)
		if err != nil {
			return err
		}
		path, err := filesystem.CheckedPath(store, filepath.Join(p.project, key), false)
		if err != nil {
			return err
		}
		if managed, err := p.IsDirectory(name, key); err != nil {
			return err
		} else if managed {
			continue
		}
		// Containers left behind by forgotten files are harmless.
		err = filepath.WalkDir(path, func(path string, entry os.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				if entry.Type().IsRegular() {
					rel, err := filepath.Rel(filepath.Join(store, p.project), path)
					if err != nil {
						return err
					}
					return &FileOverlap{Store: name, Key: rel}
				}
				return fmt.Errorf("Cannot share %s/. Review existing files in %s with stowaway status.", key, name)
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func (p *Catalog) DirectoryPath(name, key string, create bool) (string, error) {
	if err := p.checkOverlap(key, true); err != nil {
		return "", err
	}
	if !create {
		return p.SnapshotPath(name, key, false)
	}
	dir, err := p.StoreDir(name)
	if err != nil {
		return "", err
	}
	return filesystem.CheckedPath(dir, filepath.Join(p.project, key), true)
}

// Register only while installing the tree. Roll back a new marker if the
// installation fails, so later individual files stay visible.
func (p *Catalog) PublishDirectory(name, key string, install func() error) error {
	id, ok := p.ids[name]
	if !ok {
		return p.unknownStore(name)
	}
	slot := p.directorySlot(id, key)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
		return err
	}
	if info, err := filesystem.Entry(slot); err != nil {
		return err
	} else if info != nil {
		if _, _, err := p.readDirectorySlot(id, slot); err != nil {
			return err
		}
	} else if err := prepareDirectorySlot(slot, key); err != nil {
		return err
	}
	delete(p.directoryIndex, name)
	marker := filepath.Join(slot, "live")
	if err := filesystem.RequireFile(marker); err == nil {
		return install()
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err == nil {
		err = install()
	}
	if err != nil && !filesystem.TreeCommitted(err) {
		return errors.Join(err, os.Remove(marker))
	}
	return err
}

func prepareDirectorySlot(slot, key string) error {
	base := filepath.Dir(slot)
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(base, ".stage-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	if err := os.WriteFile(filepath.Join(stage, "path"), []byte(key), 0600); err != nil {
		return err
	}
	return os.Rename(stage, slot)
}

// Clone all projects, excluding deleted objects and private staging paths.
// The target store is not registered until all copies succeed.
func (p *Catalog) cloneDirectories(name, id string) error {
	root := p.directoryRoot(p.ids[name])
	projects, err := os.ReadDir(root)
	if err != nil {
		return err
	}
	for _, project := range projects {
		if project.Type()&os.ModeSymlink != 0 {
			if target, err := p.aliasTarget(root, project.Name()); err != nil {
				return err
			} else if target != "" {
				continue
			}
		}
		if !project.IsDir() {
			return fmt.Errorf("Invalid directory store entry: %s", project.Name())
		}
		catalog := *p
		catalog.project = project.Name()
		keys, err := catalog.directoryKeys(name, "")
		if err != nil {
			return err
		}
		if len(keys) > 0 {
			if err := os.MkdirAll(filepath.Join(p.directoryRoot(id), catalog.project), 0700); err != nil {
				return err
			}
		}
		for _, key := range keys {
			if err := filesystem.CopyTree(catalog.directorySlot(p.ids[name], key), catalog.directorySlot(id, key)); err != nil {
				return err
			}
		}
	}
	return nil
}
