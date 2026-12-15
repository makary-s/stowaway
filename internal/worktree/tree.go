package worktree

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/filesystem"
	"stowaway/internal/project"
	"stowaway/internal/storage"
)

type Tree struct {
	*project.Config
	Storage *storage.Catalog
}

type Access int

const (
	Inspect Access = iota
	Preview
	Change
	CatalogOnly
)

func Mutation(dryRun bool) Access {
	if dryRun {
		return Preview
	}
	return Change
}

func Load(needRules bool, access Access) (*Tree, error) {
	config, err := project.Load(needRules)
	if err != nil {
		return nil, err
	}
	return Open(config, access)
}

func Open(config *project.Config, access Access) (*Tree, error) {
	catalog, err := storage.Open(config.Directory, config.Scope, config.Project)
	if err != nil {
		return nil, err
	}
	t := &Tree{Config: config, Storage: catalog}
	if access == CatalogOnly {
		return t, nil
	}
	if config.PluginName() == "git" {
		uuid, origin, err := config.GitIdentity(false)
		if err != nil {
			return nil, err
		}
		if catalog.AffectedByMerge(uuid, origin) {
			if access != Change {
				return nil, errors.New("unfinished project merge. Run stowaway to resume")
			}
			lock, err := catalog.Lock()
			if err != nil {
				return nil, err
			}
			defer lock.Close()
			if err = catalog.Reload(); err != nil {
				return nil, err
			}
			if catalog.AffectedByMerge(uuid, origin) {
				if err = catalog.ResumeMerge(); err != nil {
					return nil, err
				}
			}
		}
		if err := catalog.ResolveGit(uuid, origin); err != nil {
			return nil, err
		}
		t.Project = catalog.ProjectID()
	}
	if catalog.UnionPending() {
		if access != Change {
			return nil, catalog.CheckUnion()
		}
		if err := t.resumeDirectory(); err != nil {
			return nil, err
		}
	}
	if access != Inspect && catalog.MergeNeeded() {
		if err := catalog.CheckMerge(); err != nil {
			return nil, err
		}
	}
	return t, nil
}

func (p *Tree) resumeDirectory() error {
	lock, err := p.Storage.Lock()
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := p.Storage.Reload(); err != nil {
		return err
	}
	if p.PluginName() == "git" {
		uuid, origin, err := p.GitIdentity(false)
		if err != nil {
			return err
		}
		if err := p.Storage.ResolveGit(uuid, origin); err != nil {
			return err
		}
		p.Project = p.Storage.ProjectID()
	}
	return p.Storage.ResumeUnion(p.Root, p.Paths, func(key string, forced bool) error {
		if forced {
			return p.CheckDirectoryUntracked(key)
		}
		if p.Ignored == nil {
			if err := p.LoadRules(); err != nil {
				return err
			}
		}
		return p.CheckDirectory(key)
	})
}

func (p *Tree) LinkedStore(key string) (string, error) {
	if err := filesystem.ValidKey(key); err != nil {
		return "", err
	}
	path := filepath.Join(p.Root, key)
	if blocked, err := filesystem.BlockedDirectory(p.Root, filepath.Dir(path)); err != nil || blocked != "" {
		return "", err
	}
	info, err := filesystem.Entry(path)
	if err != nil || info == nil || info.Mode()&os.ModeSymlink == 0 {
		return "", err
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	// Only exact absolute targets written by Stowaway establish ownership.
	if !filepath.IsAbs(target) || target != filepath.Clean(target) {
		return "", nil
	}
	return p.Storage.SnapshotOwner(target, key)
}

// KeysWithLinks includes individual links left in other working copies by
// --merge. They still point into the shared tree but are no longer snapshots
// that can be restored or forgotten independently.
func (p *Tree) KeysWithLinks(store string) ([]string, error) {
	keys, dirs, err := p.Storage.KeysWithDirectories(store)
	if err != nil {
		return nil, err
	}
	if p.Scope != "" {
		for dir := p.Scope; dir != "."; dir = filepath.Dir(dir) {
			shared, err := p.Storage.IsDirectory(store, dir)
			if err != nil {
				return nil, err
			}
			if shared {
				dirs = append(dirs, p.Scope)
				break
			}
		}
	}
	for _, dir := range dirs {
		// Only inspect candidates from storage. Detached folders may have
		// unrelated private subtrees that we cannot read.
		if blocked, err := filesystem.BlockedDirectory(p.Root, filepath.Join(p.Root, dir)); err != nil {
			return nil, err
		} else if blocked != "" {
			continue
		}
		local, err := filesystem.Entry(filepath.Join(p.Root, dir))
		if err != nil {
			return nil, err
		}
		if local == nil {
			continue
		}
		root, err := p.Storage.SnapshotPath(store, dir, false)
		if err != nil {
			return nil, err
		}
		err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if path == root && os.IsNotExist(err) {
				return nil
			}
			if err != nil || !entry.Type().IsRegular() || path == root {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			key := filepath.Join(dir, rel)
			owner, err := p.LinkedStore(key)
			if owner == store {
				keys = append(keys, key)
			}
			return err
		})
		if err != nil {
			return nil, err
		}
	}
	return keys, nil
}

func (p *Tree) LinkKeys() ([]string, error) {
	set := map[string]bool{}
	for _, name := range p.Storage.StoreNames() {
		keys, err := p.KeysWithLinks(name)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			set[k] = true
		}
	}
	return slices.Sorted(maps.Keys(set)), nil
}

func (p *Tree) Connected() ([]string, error) {
	keys, err := p.LinkKeys()
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, key := range keys {
		owner, err := p.LinkedStore(key)
		if err != nil {
			return nil, err
		}
		if owner != "" {
			set[owner] = true
		}
	}
	return slices.Sorted(maps.Keys(set)), nil
}
