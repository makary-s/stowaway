package storage

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

type Inventory struct {
	Keys, Directories, Redirects, Recorded []string
}

func (p *Catalog) Keys(name string) ([]string, error) {
	inv, err := p.Inventory(name)
	return inv.Keys, err
}

// Inventory separates restorable snapshots from the records used to
// discover older links, including redirects left by --merge.
func (p *Catalog) Inventory(name string) (Inventory, error) {
	var inv Inventory
	for project := p; project != nil; project = project.other {
		items, err := project.entries(name)
		if err != nil {
			return Inventory{}, err
		}
		// An unreadable history must not hide active files. Status reports
		// CheckHistory separately and writers require it under the lock.
		forgotten, _ := readForgotten(project.projectRoot(project.ids[name]))
		for key := range forgotten {
			if p.scope == "" || strings.HasPrefix(key, p.scope+"/") {
				inv.Recorded = append(inv.Recorded, key)
			}
		}
		for _, e := range items {
			if p.scope != "" && !strings.HasPrefix(e.key, p.scope+"/") {
				continue
			}
			inv.Recorded = append(inv.Recorded, e.key)
			if e.file || e.dir {
				inv.Keys = append(inv.Keys, e.key)
			}
			if e.dir {
				inv.Directories = append(inv.Directories, e.key)
			}
			if e.redirect {
				inv.Redirects = append(inv.Redirects, e.key)
			}
		}
	}
	for _, keys := range []*[]string{&inv.Keys, &inv.Directories, &inv.Redirects, &inv.Recorded} {
		slices.Sort(*keys)
		*keys = slices.Compact(*keys)
	}
	return inv, nil
}

func (p *Catalog) SnapshotPath(store, key string, create bool) (string, error) {
	if create {
		if err := p.CheckFile(store, key); err != nil {
			return "", err
		}
		slot, err := p.slot(store, key, true)
		if err != nil {
			return "", err
		}
		// Reserve the path for the rest of this write batch, including
		// subsequent checks before the catalog is reloaded.
		p.entryIndex[store] = append(p.entryIndex[store], entry{key: key, file: true})
		return filepath.Join(slot, filepath.Base(key)), nil
	}
	for project := p; project != nil; project = project.other {
		e, err := project.lookup(store, key)
		if err != nil {
			return "", err
		}
		root := project.projectRoot(project.ids[store])
		switch {
		case e.dir || e.file:
			return entryContent(root, key), nil
		case e.redirect:
			target, err := redirectTarget(root, key)
			if err == nil && target == "" {
				return "", fmt.Errorf("%s: %w", key, os.ErrNotExist)
			}
			return target, err
		}
	}
	if parent, err := p.DirectoryOwner(key); err != nil {
		return "", err
	} else if parent != "" {
		if root, err := p.liveDirectory(store, parent); err != nil {
			return "", err
		} else if root != "" {
			return filesystem.CheckedPath(root, strings.TrimPrefix(key, parent+"/"), false)
		}
	}
	return entryContent(p.projectRoot(p.ids[store]), key), nil
}

// LinkTarget checks the exact address written to a worktree and returns
// the physical entry to inspect. A known store with an empty path identifies
// a broken --merge redirect whose parent is now a regular file.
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
			if target != entryContent(root, key) {
				continue
			}
			if err := validEntryKey(key); err != nil {
				return "", "", false, err
			}
			slot := filepath.Dir(target)
			if err := exactDirectories(p.directory, slot, false); err != nil {
				return "", "", false, err
			}
			e, err := readEntry(slot, key)
			if os.IsNotExist(err) {
				records, err := readForgotten(root)
				if err != nil {
					return "", "", false, err
				}
				if records[key] == "" {
					return "", "", false, fmt.Errorf("Cannot check storage for %s: missing entry without a forgotten record", key)
				}
				return name, target, records[key] == "directory", nil
			}
			if err != nil {
				return "", "", false, err
			}
			tree = e.dir
			if e.redirect {
				target, err = redirectTarget(root, key)
				if err != nil {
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
	if err != nil || name == "" || path == "" {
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

// ImportKey maps a resolved source inside storage back to user data. An
// external link can point through another worktree, but never into metadata.
func (p *Catalog) ImportKey(source string) (string, error) {
	for c := p; c != nil; c = c.other {
		for name, id := range c.ids {
			root := c.projectRoot(id)
			rel, err := filepath.Rel(entriesRoot(root), source)
			if err != nil || !filepath.IsLocal(rel) {
				continue
			}
			key, _, found := strings.Cut(rel, "/"+marker+"/")
			if !found {
				break
			}
			e, err := c.lookup(name, key)
			if err != nil {
				return "", err
			}
			if e.file && source == entryContent(root, key) {
				return key, nil
			}
			if e.dir {
				sub, err := filepath.Rel(entryContent(root, key), source)
				if err == nil && filepath.IsLocal(sub) {
					return filepath.Join(key, sub), nil
				}
			}
			break
		}
	}
	return "", fmt.Errorf("cannot import %w from storage", filesystem.ErrProtected)
}
