package status

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"stowaway/internal/filesystem"
)

func workingKind(root, path, store string) (string, error) {
	if err := filesystem.CheckDirectories(root, filepath.Dir(path)); err != nil {
		return "", err
	}
	if store != "" {
		return "linked to " + store, nil
	}
	info, err := filesystem.Entry(path)
	if err != nil {
		return "", err
	}
	switch {
	case info == nil:
		return "missing", nil
	case info.Mode().IsRegular():
		return "file", nil
	case info.IsDir():
		return "directory", nil
	case info.Mode()&os.ModeSymlink == 0:
		return "special file", nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return "broken symlink", nil
		}
		return "", err
	}
	return "external symlink", nil
}

// A directory inherits the closest unambiguous store. Mixed ancestors
// must not contribute missing snapshots to an unrelated subtree.
type directoryStores map[string]string

func (sources directoryStores) record(dir, store string) {
	for ; ; dir = filepath.Dir(dir) {
		previous, ok := sources[dir]
		if ok {
			if previous == store || previous == "" {
				return
			}
			sources[dir] = ""
		} else {
			sources[dir] = store
		}
		if dir == "." {
			return
		}
	}
}

func (sources directoryStores) expected(key string) string {
	for dir := filepath.Dir(key); ; dir = filepath.Dir(dir) {
		if store, ok := sources[dir]; ok || dir == "." {
			return store
		}
	}
}
