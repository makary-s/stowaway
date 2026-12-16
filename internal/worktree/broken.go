package worktree

import (
	"errors"
	"os"
	"path/filepath"

	"stowaway/internal/filesystem"
	"stowaway/internal/selection"
)

// BrokenStore only recognizes the exact target of a managed link. A missing
// directory (including an unmounted store) is not evidence that a file was deleted.
func (p *Tree) BrokenStore(key string) (string, error) {
	path, info, err := p.Inspect(key)
	if err != nil || info == nil || info.Mode()&os.ModeSymlink == 0 {
		return "", err
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	// Stowaway writes absolute paths. Resolving a foreign relative link
	// or collapsing ".." through an alias could identify a different file.
	if !filepath.IsAbs(target) || filepath.Clean(target) != target {
		return "", nil
	}
	if p.Storage.MergeNeeded() {
		if owner, err := p.Storage.SnapshotOwner(target, key); err != nil || owner != "" {
			return "", err
		}
	}
	name, physical, _, err := p.Storage.LinkTarget(target, key)
	if err != nil || name == "" || physical == "" {
		return name, err
	}
	// LinkTarget already verified the record and its full key. A missing
	// descendant of a merged tree can also have a missing parent.
	_, err = os.Lstat(physical)
	if errors.Is(err, os.ErrNotExist) {
		return name, nil
	}
	return "", err
}

// BrokenKind classifies a link already verified by BrokenStore. A missing
// target inside a merged tree was an individual file before --merge.
func (p *Tree) BrokenKind(owner, key string) (selection.Kind, error) {
	kind, err := p.Storage.ForgottenKind(owner, key)
	if err != nil {
		return 0, err
	}
	switch kind {
	case "directory":
		return selection.Directory, nil
	case "file", "":
		return selection.File, nil
	default:
		return 0, nil
	}
}

// Use retained records instead of walking unrelated working directories.
func (p *Tree) BrokenLinks() (map[string]string, error) {
	broken := map[string]string{}
	for _, name := range p.Storage.StoreNames() {
		inv, err := p.Storage.Inventory(name)
		if err != nil {
			return nil, err
		}
		for _, key := range inv.Recorded {
			if p.Paths.Check(key) != nil {
				continue
			}
			if blocked, err := filesystem.BlockedDirectory(p.Root, filepath.Dir(filepath.Join(p.Root, key))); err != nil {
				return nil, err
			} else if blocked != "" {
				continue
			}
			if owner, err := p.BrokenStore(key); err != nil {
				return nil, err
			} else if owner != "" {
				broken[key] = owner
			}
		}
	}
	return broken, nil
}
