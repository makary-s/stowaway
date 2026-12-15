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

// Keep whole directories outside the file snapshot tree. Each physical store
// has stable paths across renames. Only content is exposed to the working copy.
func (p *Catalog) directoryRoot(id string) string {
	return filepath.Join(p.meta, "directories", id)
}

func (p *Catalog) directorySlot(id, key string) string {
	return filepath.Join(p.directoryRoot(id), p.project, fmt.Sprintf("%x", sha256.Sum256([]byte(key))))
}

// The path record survives --forget. This lets another working copy discover
// the exact dangling link without scanning the worktree or following symlinks.
func readDirectorySlot(slot string) (key string, live bool, err error) {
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
	info, err := filesystem.Entry(filepath.Join(slot, "content"))
	if err != nil {
		return "", false, err
	}
	if info != nil && !info.IsDir() {
		return "", false, fmt.Errorf("Expected a shared directory: %s", slot)
	}
	return key, info != nil, nil
}

func (p *Catalog) directoryKeys(name string, live bool, scope string) ([]string, error) {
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
		key, present, err := readDirectorySlot(filepath.Join(base, entry.Name()))
		if err != nil {
			return nil, err
		}
		if live == present && (scope == "" || strings.HasPrefix(key, scope+"/")) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (p *Catalog) DirectoryKeys(name string) ([]string, error) {
	return p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.directoryKeys(name, true, p.scope)
	})
}

func (p *Catalog) MissingDirectoryKeys(name string) ([]string, error) {
	keys, err := p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.directoryKeys(name, false, p.scope)
	})
	if err != nil || p.other == nil || len(keys) == 0 {
		return keys, err
	}
	live, err := p.DirectoryKeys(name)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(keys, func(key string) bool {
		_, found := slices.BinarySearch(live, key)
		return found
	}), nil
}

// BrokenDirectoryOwner requires both an exact link target and a surviving,
// valid record. Losing access to the store is not evidence of deletion.
func (p *Catalog) BrokenDirectoryOwner(target, key string) (string, error) {
	if !filepath.IsAbs(target) || filepath.Clean(target) != target {
		return "", nil
	}
	target, err := p.CanonicalTarget(target)
	if err != nil {
		return "", err
	}
	for id, name := range p.names {
		slot := p.directorySlot(id, key)
		if p.other != nil && target != filepath.Join(slot, "content") {
			slot = p.other.directorySlot(id, key)
		}
		if target != filepath.Join(slot, "content") {
			continue
		}
		if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
			return "", err
		}
		if _, live, err := readDirectorySlot(slot); err != nil {
			return "", fmt.Errorf("Cannot check storage for %s. Verify the store is mounted: %w", key, err)
		} else if !live {
			if p.other != nil {
				if present, err := p.IsDirectory(name, key); err != nil || present {
					return "", err
				}
			}
			return name, nil
		}
	}
	return "", nil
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
		if _, live, err := readDirectorySlot(slot); err != nil {
			return "", err
		} else if live {
			return filepath.Join(slot, "content"), nil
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
	for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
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
		keys, err = p.directoryKeys(name, true, "")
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
		// Containers left behind by forgotten files are harmless.
		err = filepath.WalkDir(path, func(path string, entry os.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if !entry.IsDir() {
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

// DirectoryPath prepares only the record. The caller publishes content once
// the complete working tree has been copied and verified.
func (p *Catalog) DirectoryPath(name, key string, create bool) (string, error) {
	id, ok := p.ids[name]
	if !ok {
		return "", p.unknownStore(name)
	}
	if err := p.checkOverlap(key, true); err != nil {
		return "", err
	}
	if !create && p.other != nil {
		if path, err := p.liveDirectory(name, key); err != nil || path != "" {
			return path, err
		}
	}
	slot := p.directorySlot(id, key)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
		return "", err
	}
	if create {
		delete(p.directoryIndex, name)
		if err := prepareDirectorySlot(slot, key); err != nil {
			return "", err
		}
	}
	return filepath.Join(slot, "content"), nil
}

func prepareDirectorySlot(slot, key string) error {
	if info, err := filesystem.Entry(slot); err != nil {
		return err
	} else if info != nil {
		_, _, err := readDirectorySlot(slot)
		return err
	}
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
		keys, err := catalog.directoryKeys(name, true, "")
		if err != nil {
			return err
		}
		for _, key := range keys {
			src := catalog.directorySlot(p.ids[name], key)
			dst := catalog.directorySlot(id, key)
			if err := os.MkdirAll(dst, 0700); err != nil {
				return err
			}
			if err := filesystem.CopyNew(filepath.Join(src, "path"), filepath.Join(dst, "path")); err != nil {
				return err
			}
			if err := filesystem.CopyTree(filepath.Join(src, "content"), filepath.Join(dst, "content")); err != nil {
				return err
			}
		}
	}
	return nil
}
