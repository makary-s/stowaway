package status

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"unicode"

	"stowaway/internal/filesystem"
	"stowaway/internal/worktree"
)

type entryKind uint8

const (
	unknown entryKind = iota
	linkedFile
	missing
	regularFile
	obsoleteLink // A broken link whose target belongs to this project and store.
	directory
	specialFile
	brokenLink
	externalLink
)

var statusTypes = []string{"linked", "local", "missing", "broken", "other"}

func (k entryKind) statusType() string {
	switch k {
	case linkedFile:
		return "linked"
	case regularFile, externalLink:
		return "local"
	case missing:
		return "missing"
	case brokenLink, obsoleteLink:
		return "broken"
	default:
		return "other"
	}
}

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
	target, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			return brokenLink, nil
		}
		return unknown, err
	}
	if target.IsDir() {
		return directory, nil
	}
	if !target.Mode().IsRegular() {
		return specialFile, nil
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
	sources    directoryStores
	snapshots  map[string][]string
	broken     map[string]string
	paths      map[string]bool
}

func discover(p *worktree.Tree) (*inventory, error) {
	paths := map[string]bool{}
	sources := directoryStores{}
	snapshots := map[string][]string{}
	var visible []string
	for _, store := range p.Storage.StoreNames() {
		dirs := map[string]bool{}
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
				dirs[filepath.Dir(key)] = true
			} else {
				snapshots[key] = append(snapshots[key], store)
			}
		}
		if len(dirs) > 0 {
			visible = append(visible, store)
			for dir := range dirs {
				sources.record(dir, store)
			}
		}
	}
	slices.Sort(visible)
	useDefault := len(visible) == 0
	if useDefault {
		visible = []string{p.Storage.DefaultStore()}
	}
	for key, stores := range snapshots {
		owner := sources.expected(key)
		if useDefault {
			owner = visible[0]
		}
		if slices.Contains(stores, owner) {
			paths[key] = true
			continue
		}
		// After unlink --keep, the last link selecting a non-default store
		// may be gone. Still report local files, never missing files from it.
		_, info, err := p.Inspect(key)
		if err == nil && info != nil && info.Mode()&os.ModeSymlink != 0 {
			info, err = os.Stat(filepath.Join(p.Root, key))
		}
		if err == nil && info != nil && info.Mode().IsRegular() {
			paths[key] = true
		}
	}
	broken, err := p.BrokenLinks()
	if err != nil {
		return nil, err
	}
	for key := range broken {
		paths[key] = true
	}

	return &inventory{
		visible: visible, useDefault: useDefault,
		sources: sources, snapshots: snapshots, broken: broken, paths: paths,
	}, nil
}

type fileState struct {
	kind            entryKind
	owner           string
	stored, ignored bool
	otherStore      bool
}

type fileStatus struct {
	fileState
	key, target string
	candidates  []string
	inspectErr  error
}

type category uint8

const (
	needsAttention category = iota
	neutral
	shared
)

func (s fileStatus) category() category {
	switch {
	case s.kind == regularFile || s.kind == externalLink:
		return neutral
	case s.kind == unknown || s.kind == obsoleteLink || s.kind == brokenLink:
		return needsAttention
	case s.kind == linkedFile:
		if !s.ignored {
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
	path := filepath.Join(p.Root, key)
	kind, inspectErr := workingKind(p.Root, path, store)
	var target string
	if kind == externalLink || kind == brokenLink {
		target, inspectErr = os.Readlink(path)
		if inspectErr != nil {
			kind = unknown
		} else if strings.IndexFunc(target, unicode.IsControl) >= 0 {
			target = strconv.Quote(target)
		}
	}
	ignored, err := p.Ignored(key)
	if err != nil {
		return fileStatus{}, err
	}
	owner := store
	if kind == brokenLink && inv.broken[key] != "" {
		kind, owner = obsoleteLink, inv.broken[key]
	}
	if owner == "" {
		if len(inv.visible) == 1 {
			owner = inv.visible[0]
		} else {
			owner = inv.sources.expected(key)
		}
	}
	stores := inv.snapshots[key]
	stored := slices.Contains(stores, owner)
	otherStore := false
	if (kind == regularFile || kind == externalLink) && len(stores) > 0 && (!stored || inv.useDefault && len(stores) > 1) {
		owner, stored, otherStore = "", false, true
		if len(stores) == 1 {
			owner, stored = stores[0], true
		}
	}
	return fileStatus{
		fileState: fileState{
			kind: kind, owner: owner, stored: stored, ignored: ignored,
			otherStore: otherStore,
		},
		key: key, target: target, inspectErr: inspectErr, candidates: stores,
	}, nil
}

// Only read contents when the user explicitly inspects a local file.
func (s fileStatus) differentVersions(p *worktree.Tree) (bool, error) {
	if s.kind != regularFile || !s.stored {
		return false, nil
	}
	snap, err := p.Storage.SnapshotPath(s.owner, s.key, false)
	if err != nil {
		return false, err
	}
	same, err := filesystem.Identical(filepath.Join(p.Root, s.key), snap)
	return !same, err
}
