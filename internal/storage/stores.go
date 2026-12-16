package storage

import (
	"fmt"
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
	projects, err := os.ReadDir(from)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, project := range projects {
		// A crash can leave private staging objects alongside project roots.
		if project.Type().IsRegular() && strings.HasPrefix(project.Name(), ".stowaway-forgotten-") ||
			project.IsDir() && strings.HasPrefix(project.Name(), ".stowaway-copy-") {
			continue
		}
		if project.Type()&os.ModeSymlink != 0 {
			id, err := p.aliasTarget(from, project.Name())
			if err != nil {
				return err
			}
			if id == "" {
				return fmt.Errorf("unexpected project symlink: %s", project.Name())
			}
			continue
		}
		if !project.IsDir() {
			return fmt.Errorf("expected a project directory: %s", project.Name())
		}
		src, dst := filepath.Join(from, project.Name()), filepath.Join(to, project.Name())
		entries, err := projectEntries(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			// A new store has no existing worktree links. Only independent
			// snapshots belong in it, without redirects or forgotten paths.
			if e.redirect {
				continue
			}
			if err := checkAddress(dst, e.key); err != nil {
				return err
			}
			slot := entrySlot(dst, e.key)
			if err := exactDirectories(to, filepath.Dir(slot), true); err != nil {
				return err
			}
			if err := filesystem.CopyTree(entrySlot(src, e.key), slot); err != nil {
				return err
			}
		}
	}
	return nil
}
