package storage

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"stowaway/internal/filesystem"
)

func (p *Catalog) projectRoot(id string) string {
	return filepath.Join(p.directory, id, p.project)
}

type entry struct {
	key                 string
	file, dir, redirect bool
}

// A slot contains exactly one payload. Its type is the live source of truth.
func readEntry(slot, key string) (entry, error) {
	if err := validEntryKey(key); err != nil {
		return entry{}, err
	}
	dir, err := os.OpenFile(slot, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_RDONLY, 0)
	if err != nil {
		return entry{}, err
	}
	defer dir.Close()
	items, err := dir.ReadDir(-1)
	if err != nil {
		return entry{}, err
	}
	if len(items) != 1 || items[0].Name() != filepath.Base(key) {
		return entry{}, fmt.Errorf("invalid shared entry at %s", slot)
	}
	mode := items[0].Type()
	e := entry{key: key, file: mode.IsRegular(), dir: mode.IsDir(), redirect: mode&os.ModeSymlink != 0}
	if !e.file && !e.dir && !e.redirect {
		return entry{}, fmt.Errorf("invalid shared entry type at %s", slot)
	}
	return e, nil
}

// A redirect is valid only for the same relative file in an ancestor's tree.
// An empty target means a regular file now occupies a parent directory.
func redirectTarget(root, key string) (string, error) {
	path := entryContent(root, key)
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
		tree := entryContent(root, parent)
		sub := strings.TrimPrefix(key, parent+"/")
		want, err := filepath.Rel(filepath.Dir(path), filepath.Join(tree, sub))
		if err != nil {
			return "", err
		}
		if target != want {
			continue
		}
		slot := filepath.Dir(tree)
		if err := filesystem.CheckDirectories(root, slot); err != nil {
			return "", err
		}
		e, err := readEntry(slot, parent)
		if err != nil {
			return "", err
		}
		if !e.dir {
			break
		}
		dst := filepath.Join(tree, sub)
		blocked, err := filesystem.BlockedDirectory(tree, filepath.Dir(dst))
		if err != nil {
			return "", err
		}
		if blocked == "" {
			return dst, nil
		}
		// A normal edit can break old links without invalidating the catalog.
		// Never traverse a symlink or treat an inaccessible path as missing.
		info, err := os.Lstat(blocked)
		if err != nil {
			return "", err
		}
		if info.Mode().IsRegular() {
			return "", nil
		}
		return "", fmt.Errorf("Expected a directory: %s", blocked)
	}
	return "", fmt.Errorf("Invalid file redirect: %s", path)
}

func (p *Catalog) entries(name string) ([]entry, error) {
	id, ok := p.ids[name]
	if !ok {
		return nil, p.unknownStore(name)
	}
	root := p.projectRoot(id)
	if err := filesystem.CheckDirectories(p.directory, root); err != nil {
		return nil, err
	}
	return projectEntries(root)
}

func projectEntries(root string) ([]entry, error) {
	if err := checkLayout(root); err != nil {
		return nil, err
	}
	base := entriesRoot(root)
	if err := exactDirectories(root, base, false); err != nil {
		return nil, err
	}
	if info, err := filesystem.Entry(base); err != nil || info == nil {
		return nil, err
	}
	dir, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	var result []entry
	err = fs.WalkDir(dir.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == "." {
			return nil
		}
		if !d.IsDir() {
			return fmt.Errorf("unexpected entry in storage: %s", path)
		}
		if d.Name() != marker {
			return validEntryKey(path)
		}
		key := filepath.Dir(path)
		if err := checkAddress(root, key); err != nil {
			return err
		}
		e, err := readEntry(entrySlot(root, key), key)
		if err != nil {
			return err
		}
		if e.redirect {
			if _, err := redirectTarget(root, key); err != nil {
				return err
			}
		}
		result = append(result, e)
		return fs.SkipDir
	})
	if err != nil {
		return nil, err
	}
	active := make(map[string]bool, len(result))
	for _, e := range result {
		if !e.redirect {
			active[e.key] = true
		}
	}
	for key := range active {
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			if active[parent] {
				return nil, fmt.Errorf("overlapping shared entries %s and %s", parent, key)
			}
		}
	}
	return result, nil
}

func (p *Catalog) lookup(name, key string) (entry, error) {
	id, ok := p.ids[name]
	if !ok {
		return entry{}, p.unknownStore(name)
	}
	root := p.projectRoot(id)
	if err := checkAddress(root, key); err != nil {
		return entry{}, err
	}
	slot := entrySlot(root, key)
	if err := exactDirectories(p.directory, slot, false); err != nil {
		return entry{}, err
	}
	if info, err := filesystem.Entry(slot); err != nil || info == nil {
		return entry{}, err
	}
	return readEntry(slot, key)
}

func (p *Catalog) IsDirectory(name, key string) (bool, error) {
	path, err := p.liveDirectory(name, key)
	return path != "", err
}

func (p *Catalog) liveDirectory(name, key string) (string, error) {
	e, err := p.lookup(name, key)
	if err != nil {
		return "", err
	}
	if e.dir {
		return entryContent(p.projectRoot(p.ids[name]), key), nil
	}
	if p.other != nil {
		return p.other.liveDirectory(name, key)
	}
	return "", nil
}

// DirectoryOwner finds a strict ancestor, even outside the command's scope.
func (p *Catalog) DirectoryOwner(key string) (string, error) {
	if err := validEntryKey(key); err != nil {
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

func (p *Catalog) CheckFile(store, key string) error {
	return p.checkOverlap(store, key, false)
}

// Enforce the hierarchy required to restore the
// snapshots together. Files in different stores may have different layouts.
func (p *Catalog) checkOverlap(store, key string, directory bool) error {
	if err := validEntryKey(key); err != nil {
		return err
	}
	if p.other != nil {
		if err := p.other.checkOverlap(store, key, directory); err != nil {
			return err
		}
	}
	if p.entryIndex == nil {
		p.entryIndex = make(map[string][]entry)
	}
	for _, name := range p.StoreNames() {
		items, ok := p.entryIndex[name]
		if !ok || directory {
			var err error
			items, err = p.entries(name)
			if err != nil {
				return err
			}
			p.entryIndex[name] = items
		}
		for _, e := range items {
			if !e.file && !e.dir {
				continue
			}
			if e.file && !directory && name != store {
				continue
			}
			if e.key == key {
				if directory == e.dir {
					continue
				}
			} else if !strings.HasPrefix(e.key, key+"/") && !strings.HasPrefix(key, e.key+"/") {
				continue
			}
			if e.file {
				return &FileOverlap{Store: name, Key: e.key}
			}
			return fmt.Errorf("Cannot share %s. Review the shared directory %s/ in %s.", key, e.key, name)
		}
	}
	return nil
}

func (p *Catalog) DirectoryPath(name, key string, create bool) (string, error) {
	if err := p.checkOverlap(name, key, true); err != nil {
		return "", err
	}
	if path, err := p.liveDirectory(name, key); err != nil || path != "" {
		return path, err
	}
	return p.prepareContent(name, key, create)
}

func (p *Catalog) prepareContent(name, key string, create bool) (string, error) {
	slot, err := p.slot(name, key, create)
	if err != nil {
		return "", err
	}
	if create {
		delete(p.entryIndex, name)
	}
	return filepath.Join(slot, filepath.Base(key)), nil
}

// Only the route to a slot can be created ahead of publication.
func (p *Catalog) slot(name, key string, create bool) (string, error) {
	if _, err := p.lookup(name, key); err != nil {
		return "", err
	}
	root := p.projectRoot(p.ids[name])
	slot := entrySlot(root, key)
	if create {
		if _, err := readForgotten(root); err != nil {
			return "", err
		}
		if err := exactDirectories(p.directory, filepath.Dir(slot), true); err != nil {
			return "", err
		}
	}
	return slot, nil
}
