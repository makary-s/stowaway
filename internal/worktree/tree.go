package worktree

import (
	"errors"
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
	uuid, origin, common, err := config.GitIdentity(false)
	if err != nil {
		return nil, err
	}
	if access != CatalogOnly && catalog.AffectedByMerge(uuid, origin, common) {
		if access != Change || common == "" {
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
		if catalog.AffectedByMerge(uuid, origin, common) {
			if err = catalog.ResumeMerge(); err != nil {
				return nil, err
			}
		}
	}
	if common != "" && access != CatalogOnly {
		if err := catalog.ResolveGit(uuid, origin, common); err != nil {
			return nil, err
		}
		t.Project = catalog.ProjectID()
		if access != Inspect && catalog.MergeNeeded() {
			if err := catalog.CheckMerge(); err != nil {
				return nil, err
			}
		}
	}
	return t, nil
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

func (p *Tree) Connected() ([]string, error) {
	keys, err := p.Storage.AllKeys()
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
