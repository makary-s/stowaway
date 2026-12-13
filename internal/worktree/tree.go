package worktree

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
	"stowaway/internal/project"
	"stowaway/internal/storage"
)

type Tree struct {
	*project.Config
	Storage *storage.Catalog
}

func Load(needRules bool) (*Tree, error) {
	config, err := project.Load(needRules)
	if err != nil {
		return nil, err
	}
	catalog, err := storage.Open(config.Directory, config.Root, config.Scope, config.Project)
	if err != nil {
		return nil, err
	}
	return &Tree{Config: config, Storage: catalog}, nil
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
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	target = filepath.Clean(target)
	if !strings.HasSuffix(target, "/"+p.Project+"/"+key) {
		return "", nil
	}
	parent, err := filesystem.Canonical(filepath.Dir(target))
	if err != nil {
		return "", err
	}
	normalized := filepath.Join(parent, filepath.Base(target))
	return p.Storage.SnapshotOwner(normalized, key)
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
