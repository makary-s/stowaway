package storage

import (
	"fmt"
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

func (p *Catalog) KeysWithDirectories(name string) ([]string, []string, error) {
	inv, err := p.Inventory(name)
	return inv.Keys, inv.Directories, err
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
		return filepath.Join(slot, "file"), nil
	}
	for project := p; project != nil; project = project.other {
		e, err := project.lookup(store, key)
		if err != nil {
			return "", err
		}
		root := project.projectRoot(project.ids[store])
		switch {
		case e.dir:
			return directoryContent(root, key), nil
		case e.file:
			return fileContent(root, key), nil
		case e.redirect:
			return redirectTarget(root, key)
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
	return fileContent(p.projectRoot(p.ids[store]), key), nil
}

// LinkTarget checks the exact address written to a worktree and returns
// the physical entry to inspect, including individual links kept by --merge.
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
			content := directoryContent(root, key)
			tree = target == content
			if !tree && target != fileContent(root, key) {
				continue
			}

			slot := filepath.Dir(target)
			if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
				return "", "", false, err
			}
			e, err := readEntry(slot, key)
			if err != nil {
				return "", "", false, fmt.Errorf("Cannot check storage for %s: %w", key, err)
			}
			if !tree && e.redirect {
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
	if err != nil || name == "" {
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
