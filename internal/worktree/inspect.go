package worktree

import (
	"os"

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
