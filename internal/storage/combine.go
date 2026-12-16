package storage

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

type FileOverlap struct{ Store, Key string }

func (e *FileOverlap) Error() string {
	return fmt.Sprintf("Already shared separately in %s: %s", e.Store, e.Key)
}

// A merge affects only the selected store. Reject other layouts before
// staging anything, including a separately managed nested directory.
func (p *Catalog) MergeFiles(store, key string) (map[string]string, error) {
	if p.other != nil {
		return nil, errors.New("Finish merging Git projects before combining files.")
	}
	files := make(map[string]string)
	for _, name := range p.StoreNames() {
		items, err := p.entries(name)
		if err != nil {
			return nil, err
		}
		for _, e := range items {
			if !e.file && !e.dir {
				continue
			}
			if e.key == key || strings.HasPrefix(key, e.key+"/") {
				return nil, fmt.Errorf("%s is already shared in %s. Inspect it with stowaway status.", e.key, name)
			}
			rel, child := strings.CutPrefix(e.key, key+"/")
			if !child {
				continue
			}
			if e.dir || name != store {
				return nil, fmt.Errorf("Cannot combine %s with an independent entry in %s: %s", key, name, e.key)
			}
			files[rel] = entryContent(p.projectRoot(p.ids[name]), e.key)
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("No separately shared files under %s in %s.", key, store)
	}
	return files, nil
}

func (p *Catalog) MergeDirectory(store, key, work, snap string, policy filesystem.PathPolicy, plan filesystem.TreeUnion, forced bool) error {
	if err := p.CheckUnion(); err != nil {
		return err
	}
	id := p.ids[store]
	if id == "" || snap != entryContent(p.projectRoot(id), key) {
		return fmt.Errorf("Shared path changed for %s", key)
	}
	files, err := p.MergeFiles(store, key)
	if err != nil {
		return err
	}
	content, err := p.prepareContent(store, key, true)
	if err != nil {
		return err
	}
	j := unionJournal{Project: p.project, Store: id, Key: key, Work: work, Forced: forced, Files: slices.Sorted(maps.Keys(files))}
	return policy.ApplyUnion(work, files, content, p.meta, plan, p.unionWriter(j))
}
