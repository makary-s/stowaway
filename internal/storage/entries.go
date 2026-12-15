package storage

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"stowaway/internal/filesystem"
)

var entryEscapes = strings.NewReplacer("%", "%25", "／", "%EF%BC%8F", "/", "／")

func entryName(key string) string {
	name := entryEscapes.Replace(key)
	// Keep dot paths visible in Finder and distinct from private staging paths.
	if strings.HasPrefix(name, ".") {
		name = "／" + name
	}
	const maxBytes = 255
	if len(name) <= maxBytes {
		return name
	}
	// A literal percent is escaped, so a short name cannot mimic this suffix.
	sum := sha256.Sum256([]byte(key))
	suffix := fmt.Sprintf("%%~%x", sum[:12])
	end := maxBytes - len(suffix)
	for !utf8.RuneStart(name[end]) {
		end--
	}
	return name[:end] + suffix
}

// Each path has its own slot so sharing a child cannot revive a forgotten parent.
func entrySlot(root, key string) string {
	return filepath.Join(root, "entries", entryName(key))
}

func directoryContent(root, key string) string {
	return filepath.Join(entrySlot(root, key), "directory")
}

func fileContent(root, key string) string {
	return filepath.Join(entrySlot(root, key), "file")
}

func (p *Catalog) projectRoot(id string) string {
	return filepath.Join(p.directory, id, p.project)
}

type entry struct {
	key                 string
	file, dir, redirect bool
}

// A forgotten entry retains its key. The two distinct target names keep
// existing symlinks broken when the other kind is later shared.
func readEntry(slot, expected string) (entry, error) {
	f, _, err := filesystem.OpenRegular(filepath.Join(slot, "path"))
	if err != nil {
		return entry{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	if err != nil {
		return entry{}, err
	}
	key := string(data)
	if filesystem.ValidKey(key) != nil || filepath.Base(slot) != entryName(key) || expected != "" && key != expected {
		return entry{}, fmt.Errorf("Invalid shared path record: %s", slot)
	}
	file, err := filesystem.Entry(filepath.Join(slot, "file"))
	if err != nil {
		return entry{}, err
	}
	dir, err := filesystem.Entry(filepath.Join(slot, "directory"))
	if err != nil {
		return entry{}, err
	}
	if dir != nil && (!dir.IsDir() || file != nil) {
		return entry{}, fmt.Errorf("Invalid shared directory: %s", slot)
	}
	e := entry{key: key, dir: dir != nil}
	if file != nil {
		switch {
		case file.Mode().IsRegular():
			e.file = true
		case file.Mode()&os.ModeSymlink != 0:
			e.redirect = true
		default:
			return entry{}, fmt.Errorf("Invalid shared file: %s", slot)
		}
	}
	return e, nil
}

// A redirect is valid only for the same relative file in an ancestor's tree.
// Check the exact relative address before inspecting anything inside the tree.
func redirectTarget(root, key string) (string, error) {
	path := fileContent(root, key)
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
		tree := directoryContent(root, parent)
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
		return filesystem.CheckedPath(tree, sub, false)
	}
	return "", fmt.Errorf("Invalid file redirect: %s", path)
}

func (p *Catalog) entries(name string) ([]entry, error) {
	id, ok := p.ids[name]
	if !ok {
		return nil, p.unknownStore(name)
	}
	root := p.projectRoot(id)
	base := filepath.Join(root, "entries")
	if err := filesystem.CheckDirectories(p.directory, base); err != nil {
		return nil, err
	}
	items, err := os.ReadDir(base)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []entry
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".stage-") {
			continue
		}
		slot := filepath.Join(base, item.Name())
		if !item.IsDir() {
			return nil, fmt.Errorf("Expected a shared path record: %s", slot)
		}
		e, err := readEntry(slot, "")
		if err != nil {
			return nil, err
		}
		if e.redirect {
			if _, err := redirectTarget(root, e.key); err != nil {
				return nil, err
			}
		}
		result = append(result, e)
	}
	return result, nil
}

func (p *Catalog) lookup(name, key string) (entry, error) {
	id, ok := p.ids[name]
	if !ok {
		return entry{}, p.unknownStore(name)
	}
	if err := filesystem.ValidKey(key); err != nil {
		return entry{}, err
	}
	slot := entrySlot(p.projectRoot(id), key)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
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
		return directoryContent(p.projectRoot(p.ids[name]), key), nil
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

func (p *Catalog) CheckFile(store, key string) error {
	return p.checkOverlap(store, key, false)
}

// Physical slots are flat. Enforce the hierarchy required to restore the
// snapshots together. Files in different stores may have different layouts.
func (p *Catalog) checkOverlap(store, key string, directory bool) error {
	if err := filesystem.ValidKey(key); err != nil {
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
	return filepath.Join(slot, "directory"), nil
}

func (p *Catalog) slot(name, key string, create bool) (string, error) {
	e, err := p.lookup(name, key)
	if err != nil {
		return "", err
	}
	slot := entrySlot(p.projectRoot(p.ids[name]), key)
	if create && e.key == "" {
		if err := prepareSlot(slot, key); err != nil {
			return "", err
		}
	}
	return slot, nil
}

func prepareSlot(slot, key string) error {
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
