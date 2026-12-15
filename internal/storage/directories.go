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
	"unicode/utf8"

	"stowaway/internal/filesystem"
)

var directoryEscapes = strings.NewReplacer("%", "%25", "／", "%EF%BC%8F", "/", "／")

func directoryName(key string) string {
	name := directoryEscapes.Replace(key)
	// Keep dot folders visible in Finder and distinct from private staging paths.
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

// Each tree has its own slot so sharing a child cannot revive a forgotten parent.
func directoryContent(root, key string) string {
	return filepath.Join(root, "directories", directoryName(key), "content")
}

func (p *Catalog) projectRoot(id string) string {
	return filepath.Join(p.directory, id, p.project)
}

func readDirectorySlot(slot, expected string) (key string, live bool, err error) {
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
	if filesystem.ValidKey(key) != nil || filepath.Base(slot) != directoryName(key) || expected != "" && key != expected {
		return "", false, fmt.Errorf("Invalid shared directory record: %s", slot)
	}
	content := filepath.Join(slot, "content")
	info, err := filesystem.Entry(content)
	if err != nil || info == nil {
		return key, false, err
	}
	if !info.IsDir() {
		return "", false, fmt.Errorf("Expected a shared directory: %s", content)
	}
	return key, true, nil
}

func (p *Catalog) directoryKeys(name, scope string, live bool) ([]string, error) {
	id, ok := p.ids[name]
	if !ok {
		return nil, p.unknownStore(name)
	}
	base := filepath.Join(p.projectRoot(id), "directories")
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
		key, present, err := readDirectorySlot(filepath.Join(base, entry.Name()), "")
		if err != nil {
			return nil, err
		}
		if present == live && (scope == "" || strings.HasPrefix(key, scope+"/")) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys, nil
}

func (p *Catalog) DirectoryKeys(name string) ([]string, error) {
	return p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.directoryKeys(name, p.scope, true)
	})
}

func (p *Catalog) ForgottenDirectories(name string) ([]string, error) {
	return p.collectKeys(func(project *Catalog) ([]string, error) {
		return project.directoryKeys(name, "", false)
	})
}

func (p *Catalog) IsDirectory(name, key string) (bool, error) {
	path, err := p.liveDirectory(name, key)
	return path != "", err
}

func (p *Catalog) liveDirectory(name, key string) (string, error) {
	content, _, err := p.directoryRecord(name, key)
	if err != nil || content != "" || p.other == nil {
		return content, err
	}
	return p.other.liveDirectory(name, key)
}

// A forgotten directory retains its record even when content is absent.
func (p *Catalog) directoryRecord(name, key string) (content string, recorded bool, err error) {
	id, ok := p.ids[name]
	if !ok {
		return "", false, p.unknownStore(name)
	}
	content = directoryContent(p.projectRoot(id), key)
	slot := filepath.Dir(content)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
		return "", false, err
	}
	if info, err := filesystem.Entry(slot); err != nil || info == nil {
		return "", false, err
	}
	_, live, err := readDirectorySlot(slot, key)
	if !live {
		return "", err == nil, err
	}
	return content, true, nil
}

func (p *Catalog) HasRecordedAncestor(name, key string) (bool, error) {
	if err := filesystem.ValidKey(key); err != nil {
		return false, err
	}
	for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
		if _, recorded, err := p.directoryRecord(name, parent); err != nil || recorded {
			return recorded, err
		}
	}
	return false, nil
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
		keys, err = p.directoryKeys(name, "", true)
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
		path, err := filesystem.CheckedPath(store, filepath.Join(p.project, "files", key), false)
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
					rel, err := filepath.Rel(filepath.Join(store, p.project, "files"), path)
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
	if _, err := p.StoreDir(name); err != nil {
		return "", err
	}
	if err := p.checkOverlap(key, true); err != nil {
		return "", err
	}
	if path, err := p.liveDirectory(name, key); err != nil || path != "" {
		return path, err
	}
	return p.prepareContent(name, key, create)
}

func (p *Catalog) prepareContent(name, key string, create bool) (string, error) {
	content := directoryContent(p.projectRoot(p.ids[name]), key)
	if !create {
		return content, nil
	}
	slot := filepath.Dir(content)
	if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
		return "", err
	}
	if info, err := filesystem.Entry(slot); err != nil {
		return "", err
	} else if info == nil {
		if err := prepareDirectorySlot(slot, key); err != nil {
			return "", err
		}
	}
	delete(p.directoryIndex, name)
	return content, nil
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
