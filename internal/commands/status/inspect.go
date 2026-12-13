package status

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

type entryKind uint8

const (
	unknown entryKind = iota
	linkedFile
	missing
	regularFile
	unlinkedFile // A local file occupies the path of a shared snapshot.
	directory
	specialFile
	brokenLink
	externalLink
)

func workingKind(root, path, store string) (entryKind, error) {
	if err := filesystem.CheckDirectories(root, filepath.Dir(path)); err != nil {
		return unknown, err
	}
	if store != "" {
		return linkedFile, nil
	}
	info, err := filesystem.Entry(path)
	if err != nil {
		return unknown, err
	}
	switch {
	case info == nil:
		return missing, nil
	case info.Mode().IsRegular():
		return regularFile, nil
	case info.IsDir():
		return directory, nil
	case info.Mode()&os.ModeSymlink == 0:
		return specialFile, nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return brokenLink, nil
		}
		return unknown, err
	}
	return externalLink, nil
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

type inventory struct {
	visible    []string
	useDefault bool
	locations  map[string][]string
	sources    directoryStores
	snapshots  map[string]map[string]bool
	detached   map[string]bool
	paths      map[string]bool
}

func discover(p *worktree.Tree) (*inventory, error) {
	visible, err := p.Connected()
	if err != nil {
		return nil, err
	}
	useDefault := len(visible) == 0
	if useDefault {
		visible = []string{p.Storage.DefaultStore()}
	}
	paths := map[string]bool{}
	sources := directoryStores{}
	snapshots := map[string]map[string]bool{}
	locations := map[string][]string{}
	for _, store := range visible {
		dirs := map[string]bool{}
		snapshots[store] = map[string]bool{}
		keys, err := p.Storage.Keys(store)
		if err != nil {
			return nil, err
		}
		for _, key := range keys {
			linked, err := p.LinkedStore(key)
			if err != nil {
				return nil, err
			}
			if linked == store {
				paths[key] = true
				if len(visible) > 1 {
					dirs[filepath.Dir(key)] = true
				}
			} else if !p.Storage.Removed(store, key) {
				snapshots[store][key] = true
			}
		}
		locations[store] = slices.Sorted(maps.Keys(dirs))
		for dir := range dirs {
			sources.record(dir, store)
		}
	}
	for store, keys := range snapshots {
		for key := range keys {
			if len(visible) == 1 || sources.expected(key) == store {
				paths[key] = true
			}
		}
	}
	detachedKeys, err := p.Storage.ListDetached()
	if err != nil {
		return nil, err
	}
	detached := map[string]bool{}
	for _, key := range detachedKeys {
		detached[key] = true
		paths[key] = true
	}

	return &inventory{
		visible: visible, useDefault: useDefault, locations: locations,
		sources: sources, snapshots: snapshots, detached: detached, paths: paths,
	}, nil
}

type fileState struct {
	kind                       entryKind
	store                      string
	detached, ignored, removed bool
}

type fileStatus struct {
	fileState
	key, owner string
	stored     bool
	inspectErr error
}

func (s fileState) localOnly() bool {
	return s.detached && (s.kind == regularFile || s.kind == missing)
}

type category uint8

const (
	needsAttention category = iota
	neutral
	shared
)

func (s fileStatus) category() category {
	switch {
	case s.localOnly():
		return neutral
	case s.kind == unknown || s.detached:
		return needsAttention
	case s.kind == linkedFile:
		if !s.ignored || s.removed {
			return needsAttention
		}
		return shared
	case s.stored && (s.ignored || s.kind != missing):
		return needsAttention
	default:
		return neutral
	}
}

func (inv *inventory) inspect(p *worktree.Tree, key string) (fileStatus, error) {
	store, err := p.LinkedStore(key)
	if err != nil {
		return fileStatus{}, err
	}
	kind, inspectErr := workingKind(p.Root, filepath.Join(p.Root, key), store)
	ignored, err := p.Ignored(key)
	if err != nil {
		return fileStatus{}, err
	}
	owner := store
	if owner == "" && inv.detached[key] {
		owner = p.Storage.DetachedStore(key)
	}
	if owner == "" {
		if len(inv.visible) == 1 {
			owner = inv.visible[0]
		} else {
			owner = inv.sources.expected(key)
		}
	}
	stored := inv.snapshots[owner][key]
	if kind == regularFile && stored && !inv.detached[key] {
		kind = unlinkedFile
	}
	return fileStatus{
		fileState: fileState{
			kind: kind, store: store, detached: inv.detached[key], ignored: ignored,
			removed: owner != "" && p.Storage.Removed(owner, key),
		},
		key: key, owner: owner, inspectErr: inspectErr, stored: stored,
	}, nil
}

// Compare contents only for an explicit path that could be reattached.
func (s fileStatus) differentVersions(p *worktree.Tree) (bool, error) {
	if !s.localOnly() || !s.ignored || s.removed || s.kind != regularFile {
		return false, nil
	}
	snap, err := p.Storage.SnapshotPath(s.owner, s.key, false)
	if err != nil {
		return false, err
	}
	same, err := filesystem.Identical(filepath.Join(p.Root, s.key), snap)
	return !same, err
}
