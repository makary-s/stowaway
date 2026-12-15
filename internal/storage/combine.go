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

func (p *Catalog) MergeDirectory(store, key, work, snap string, policy filesystem.PathPolicy, plan filesystem.TreeUnion, forced bool) error {
	if err := p.CheckUnion(); err != nil {
		return err
	}
	id := p.ids[store]
	if id == "" || snap != filepath.Join(p.projectRoot(id), "files", key) {
		return fmt.Errorf("Shared path changed for %s", key)
	}
	content, err := p.prepareContent(store, key, true)
	if err != nil {
		return err
	}
	j := unionJournal{Project: p.project, Store: id, Key: key, Work: work, Forced: forced}
	err = policy.ApplyUnion(work, snap, content, p.meta, plan, p.unionWriter(j))
	if p.union != nil {
		// A normal failure rolls back publication. Keep the journal if the
		// published tree survived a failed rollback.
		if _, statErr := os.Lstat(content); os.IsNotExist(statErr) {
			return errors.Join(err, p.clearUnion())
		}
	}
	return err
}

// Only --merge leaves a redirect in the file namespace. Never follow an
// arbitrary storage link, even when it points somewhere else in this store.
func checkRedirect(root, key string) error {
	path := filepath.Join(root, "files", key)
	content := directoryContent(root, key)
	rel, err := filepath.Rel(filepath.Dir(path), content)
	if err != nil {
		return err
	}
	if !filesystem.PointsTo(path, rel) {
		return fmt.Errorf("Invalid file redirect: %s", path)
	}
	slot := filepath.Dir(content)
	if err := filesystem.CheckDirectories(root, slot); err != nil {
		return err
	}
	_, live, err := readDirectorySlot(slot, key)
	if err != nil {
		return err
	}
	if !live {
		return fmt.Errorf("Missing shared directory for %s", path)
	}
	return nil
}

func (p *Catalog) ForgetDirectory(store, key, snap, version string, policy filesystem.PathPolicy) error {
	root := p.projectRoot(p.ids[store])
	path, err := filesystem.CheckedPath(root, filepath.Join("files", key), false)
	if err != nil {
		return err
	}
	info, err := filesystem.Entry(path)
	if err != nil {
		return err
	}
	// Remove the redirect first. Even an interrupted forget must leave the
	// project readable without a redirect pointing at a missing tree.
	var redirect string
	if info != nil && info.Mode()&os.ModeSymlink != 0 {
		if err := checkRedirect(root, key); err != nil {
			return err
		}
		redirect, err = filepath.Rel(filepath.Dir(path), snap)
		if err != nil {
			return err
		}
		if err := filesystem.Unlink(path, redirect); err != nil {
			return err
		}
	}
	err = policy.ForgetTree(snap, version, false)
	if err != nil && !filesystem.TreeCommitted(err) {
		if redirect != "" {
			return errors.Join(err, os.Symlink(redirect, path))
		}
		return err
	}
	delete(p.directoryIndex, store)
	return err
}

func (p *Catalog) ForgetFile(store, snap string, info os.FileInfo, kept string) error {
	root, err := p.StoreDir(store)
	if err != nil {
		return err
	}
	return filesystem.Forget(snap, root, info, kept)
}
