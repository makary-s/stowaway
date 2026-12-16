package worktree

import (
	"os"
	"path/filepath"

	"stowaway/internal/filesystem"
)

// Inspect returns the checked working path and its entry without following the final link.
func (p *Tree) Inspect(key string) (string, os.FileInfo, error) {
	path, err := filesystem.CheckedPath(p.Root, key, false)
	if err != nil {
		return "", nil, err
	}
	info, err := filesystem.Entry(path)
	return path, info, err
}

// CheckTarget checks the resolved source of an external link. The project
// itself may live under an unrelated directory with a reserved name.
func (p *Tree) CheckTarget(source string) error {
	if rel, err := filepath.Rel(p.Directory, source); err == nil && filepath.IsLocal(rel) {
		key, err := p.Storage.ImportKey(source)
		if err != nil {
			return err
		}
		return p.Paths.Check(key)
	}
	if rel, err := filepath.Rel(p.Root, source); err == nil && filepath.IsLocal(rel) {
		return p.Paths.Check(rel)
	}
	return p.Paths.Check(source)
}

func (p *Tree) CheckStoredTree(store, key string, allowLinks bool) error {
	snap, err := p.Storage.SnapshotPath(store, key, false)
	if err != nil {
		return err
	}
	return p.Paths.CheckTree(snap, allowLinks)
}
