package status

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"stowaway/internal/commands/internal/inspection"
	"stowaway/internal/filesystem"
	"stowaway/internal/project"
	"stowaway/internal/selection"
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

type inventory struct {
	*inspection.Inventory
	broken map[string]string
}

func discover(p *worktree.Tree) (*inventory, error) {
	stored, err := inspection.Stored(p)
	if err != nil {
		return nil, err
	}
	broken, err := p.BrokenLinks()
	if err != nil {
		return nil, err
	}
	for key := range broken {
		stored.Paths[key] = true
	}
	return &inventory{stored, broken}, nil
}

type fileState struct {
	kind             entryKind
	owner            string
	stored, ignored  bool
	trackedBy        string
	otherStore, tree bool
	unknownKind      bool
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
	case s.inspectErr != nil:
		return needsAttention
	case s.kind == linkedFile:
		if !s.ignored {
			return needsAttention
		}
		return shared
	case s.trackedBy != "":
		return neutral
	case s.kind == regularFile || s.kind == externalLink:
		return neutral
	case s.kind == unknown || s.kind == obsoleteLink || s.kind == brokenLink:
		return needsAttention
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
	if err := p.Paths.Check(key); err != nil {
		kind := unknown
		if store != "" {
			kind = linkedFile
		}
		return fileStatus{fileState: fileState{kind: kind, owner: store}, key: key, inspectErr: err}, nil
	}
	path := filepath.Join(p.Root, key)
	kind, inspectErr := workingKind(p.Root, path, store)
	tree := kind == directory
	if tree {
		kind = regularFile
		if local, e := os.Lstat(path); e == nil && local.Mode()&os.ModeSymlink != 0 {
			kind = externalLink
		}
	}
	var target string
	if kind == externalLink || kind == brokenLink {
		target, inspectErr = os.Readlink(path)
		if inspectErr != nil {
			kind = unknown
		}
	}
	// A broken parent can block a stored child. Report the child's error
	// without looking for ignore files through the link or hiding the parent.
	ignored := false
	if inspectErr == nil {
		ignored, err = p.Ignored(key)
		if err != nil {
			return fileStatus{}, err
		}
	}
	owner := store
	if kind == brokenLink && inv.broken[key] != "" {
		kind, owner = obsoleteLink, inv.broken[key]
	}
	if owner == "" {
		owner = inv.Owner(key)
	}
	stores := inv.Snapshots[key]
	stored := slices.Contains(stores, owner)
	otherStore := false
	if (kind == regularFile || kind == externalLink) && len(stores) > 0 && (!stored || inv.UseDefault && len(stores) > 1) {
		owner, stored, otherStore = "", false, true
		if len(stores) == 1 {
			owner, stored = stores[0], true
		}
	}
	if owner != "" && kind != obsoleteLink && (stored || kind == linkedFile) {
		sharedDir, e := p.Storage.IsDirectory(owner, key)
		if e != nil {
			return fileStatus{}, e
		}
		if (kind == regularFile || kind == externalLink) && tree != sharedDir {
			inspectErr = errors.New("Local and shared types differ. Move the local entry before restoring.")
		}
		tree = tree || sharedDir
	}
	unknownKind := false
	if kind == obsoleteLink {
		if was, e := p.BrokenKind(owner, key); e != nil {
			return fileStatus{}, e
		} else {
			tree, unknownKind = was == selection.Directory, was == 0
		}
	}
	if inspectErr == nil && tree && kind != obsoleteLink {
		switch err := p.CheckDirectoryIgnore(key); err {
		case project.ErrDirectoryNotIgnored, project.ErrLinkNotIgnored:
			ignored = false
		case nil:
		default:
			return fileStatus{}, err
		}
	}
	var trackedBy string
	if kind == linkedFile {
		var tracked bool
		tracked, inspectErr = p.Tracked(key)
		if tracked {
			trackedBy = p.VCSName
		}
		if tree {
			inspectErr = errors.Join(inspectErr, p.CheckStoredTree(owner, key, true))
		}
	} else if inspectErr == nil {
		if tree && kind != obsoleteLink {
			inspectErr = p.CheckDirectoryUntracked(key)
			if inspectErr == nil && kind == regularFile {
				inspectErr = p.Paths.CheckTree(path, true)
			}
			if inspectErr == nil && stored {
				inspectErr = p.CheckStoredTree(owner, key, kind != missing)
			}
		} else if !ignored || kind == obsoleteLink {
			inspectErr = p.CheckFileUntracked(key)
		} else {
			inspectErr = p.CheckFile(key)
		}
		if inspectErr == nil && kind == externalLink {
			source, e := filepath.EvalSymlinks(path)
			if e != nil {
				inspectErr = e
			} else {
				inspectErr = p.CheckTarget(source)
				if inspectErr == nil && tree {
					inspectErr = p.Paths.CheckTree(source, true)
				}
			}
		}
		if project.IsTracked(inspectErr) {
			trackedBy, inspectErr = p.VCSName, nil
		}
	}
	return fileStatus{
		fileState: fileState{
			kind: kind, owner: owner, stored: stored, ignored: ignored, trackedBy: trackedBy,
			otherStore: otherStore, tree: tree, unknownKind: unknownKind,
		},
		key: key, target: target, inspectErr: inspectErr, candidates: stores,
	}, nil
}

// Only read contents when the user explicitly inspects a local file.
func (s fileStatus) differentVersions(p *worktree.Tree) (bool, error) {
	if s.tree || s.trackedBy != "" || s.inspectErr != nil || s.kind != regularFile || !s.stored {
		return false, nil
	}
	snap, err := p.Storage.SnapshotPath(s.owner, s.key, false)
	if err != nil {
		return false, err
	}
	same, err := filesystem.Identical(filepath.Join(p.Root, s.key), snap)
	return !same, err
}
