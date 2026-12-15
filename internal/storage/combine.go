package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"stowaway/internal/filesystem"
)

type FileOverlap struct{ Store, Key string }

func (e *FileOverlap) Error() string {
	return fmt.Sprintf("Already shared separately in %s: %s", e.Store, e.Key)
}

// A merge affects only the selected store. Reject other layouts before
// staging anything, including a separately managed nested directory.
func (p *Catalog) MergeFiles(store, key string) ([]string, error) {
	if p.other != nil {
		return nil, errors.New("Finish merging Git projects before combining files.")
	}
	var files []string
	for _, name := range p.StoreNames() {
		keys, err := p.Keys(name)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			if k == key {
				return nil, fmt.Errorf("%s is already shared in %s. Inspect it with stowaway status.", key, name)
			}
			if !strings.HasPrefix(k, key+"/") {
				continue
			}
			dir, err := p.IsDirectory(name, k)
			if err != nil {
				return nil, err
			}
			if dir || name != store {
				return nil, fmt.Errorf("Cannot combine %s with an independent entry in %s: %s", key, name, k)
			}
			files = append(files, k)
		}
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("No separately shared files under %s in %s.", key, store)
	}
	return files, nil
}

func (p *Catalog) MergeDirectory(store, key, work, snap string, policy filesystem.PathPolicy, plan filesystem.TreeUnion) error {
	id := p.ids[store]
	if id == "" || snap != filepath.Join(p.directory, id, p.project, key) {
		return fmt.Errorf("Shared path changed for %s", key)
	}
	return policy.ApplyUnion(work, snap, p.meta, plan, func(install func() error) error {
		return p.PublishDirectory(store, key, install)
	})
}

func (p *Catalog) ForgetDirectory(store, key, snap, version string, policy filesystem.PathPolicy) error {
	if err := policy.ForgetTree(snap, version, false); err != nil {
		return err
	}
	delete(p.directoryIndex, store)
	id := p.ids[store]
	return os.Remove(filepath.Join(p.directorySlot(id, key), "live"))
}

// ForgetFile retires an old folder record when the same path was reused
// for a file. Otherwise --prune path/ could remove a broken file link.
func (p *Catalog) ForgetFile(store, key, snap string, info os.FileInfo, kept string) error {
	root, err := p.StoreDir(store)
	if err != nil {
		return err
	}
	if wasDir, err := p.WasDirectory(store, key); err != nil {
		return err
	} else if wasDir {
		slot := p.directorySlot(p.ids[store], key)
		stage, err := os.MkdirTemp(filepath.Dir(slot), ".stage-")
		if err != nil {
			return err
		}
		defer os.Remove(stage)
		record := filepath.Join(stage, "record")
		if err := os.Rename(slot, record); err != nil {
			return err
		}
		defer os.Remove(record)
		defer os.Remove(filepath.Join(record, "path"))
	}
	return filesystem.Forget(snap, root, info, kept)
}
