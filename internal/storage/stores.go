package storage

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

func (p *Catalog) Create(name, original string) error {
	if err := storeName(name); err != nil {
		return err
	}
	if p.ids[name] != "" {
		return fmt.Errorf("Storage already exists: %s", name)
	}
	objects := filepath.Join(p.meta, "objects")
	if err := filesystem.CheckDirectories(p.meta, objects); err != nil {
		return err
	}
	if err := os.MkdirAll(objects, 0700); err != nil {
		return err
	}
	target, err := os.MkdirTemp(objects, "store-")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(target)
		}
	}()
	id, err := filepath.Rel(p.directory, target)
	if err != nil {
		return err
	}
	if original != "" {
		source, err := p.StoreDir(original)
		if err != nil {
			return err
		}
		if err := p.copyStoreTree(source, target); err != nil {
			return err
		}
	}
	p.state.Names = append(p.state.Names, namedStore{name, id})
	if err := p.save(); err != nil {
		return err
	}
	published = true
	return p.Reload()
}

func (p *Catalog) Rename(from, to string) error {
	if err := storeName(to); err != nil {
		return err
	}
	id := p.ids[from]
	if id == "" {
		return p.unknownStore(from)
	}
	if from == to {
		return nil
	}
	if p.ids[to] != "" {
		return fmt.Errorf("Storage already exists: %s", to)
	}
	p.state.Names = slices.DeleteFunc(p.state.Names, func(s namedStore) bool { return s.ID == id })
	p.state.Names = append(p.state.Names, namedStore{to, id})
	if err := p.save(); err != nil {
		return err
	}
	return p.Reload()
}

func (p *Catalog) SetDefault(name string) error {
	id := p.ids[name]
	if id == "" {
		return p.unknownStore(name)
	}
	p.state.DefaultID = id
	return p.save()
}

func (p *Catalog) copyStoreTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if path == from && os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if path == from {
			return nil
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 && filepath.Dir(path) == from {
			if id, err := p.aliasTarget(from, rel); err != nil || id != "" {
				return err
			}
		}
		target := filepath.Join(to, rel)
		project, sub, _ := strings.Cut(rel, "/")
		if d.IsDir() && filepath.Base(sub) == "directory" && strings.HasPrefix(sub, "entries/") && strings.Count(sub, "/") == 2 {
			if err := filesystem.CopyTree(path, target); err != nil {
				return err
			}
			return filepath.SkipDir
		}
		if d.Type()&os.ModeSymlink != 0 {
			// A new store has no existing individual links to redirect.
			return checkRedirect(filepath.Join(from, project), sub)
		}
		if d.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("Cannot clone non-regular snapshot: %s", path)
		}
		return filesystem.CopyNew(path, target)
	})
}

func checkRedirect(root, sub string) error {
	if !strings.HasPrefix(sub, "entries/") || !strings.HasSuffix(sub, "/file") || strings.Count(sub, "/") != 2 {
		return fmt.Errorf("Unexpected symbolic link: %s", sub)
	}
	slot := filepath.Dir(filepath.Join(root, sub))
	e, err := readEntry(slot, "")
	if err != nil {
		return err
	}
	_, err = redirectTarget(root, e.key)
	return err
}
