package storage

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

// The journal is committed with the index. While present, no command may
// treat either project as complete. Each root can be resumed independently.
type mergeJournal struct {
	From  string              `json:"from"`
	To    string              `json:"to"`
	Roots map[string]rootPlan `json:"roots"`
}

type mergeItem struct {
	store, key, path string
	directory        bool
}

type rootPlan struct {
	Source string `json:"source"`
	Union  string `json:"union"`
}

func (p *Catalog) CheckMerge() error {
	_, err := p.planMerge()
	return err
}

func (p *Catalog) planMerge() (*mergeJournal, error) {
	primary := *p
	primary.other = nil
	if err := primary.checkMerge(p.other); err != nil {
		return nil, err
	}
	j := &mergeJournal{From: p.other.project, To: p.project, Roots: map[string]rootPlan{}}
	for _, name := range p.StoreNames() {
		id := p.ids[name]
		for _, root := range []string{filepath.Join(p.directory, id), p.directoryRoot(id)} {
			path := filepath.Join(root, j.From)
			if err := filesystem.CheckDirectories(p.directory, path); err != nil {
				return nil, err
			}
			if info, err := filesystem.Entry(path); err != nil {
				return nil, err
			} else if info == nil {
				continue
			}
			plan, err := planRoot(path, filepath.Join(root, j.To))
			if err != nil {
				return nil, fmt.Errorf("cannot merge store %s: %w", name, err)
			}
			key, _ := filepath.Rel(p.directory, root)
			j.Roots[key] = plan
		}
	}
	return j, nil
}

// Bind recovery to the checked source and exact union. A retry can see a
// partially copied destination, but must never incorporate later edits.
func planRoot(from, to string) (rootPlan, error) {
	var policy filesystem.PathPolicy
	src, version, err := policy.TreeEntries(from)
	if err != nil {
		return rootPlan{}, err
	}
	dst := map[string]filesystem.TreeEntry{}
	if info, err := filesystem.Entry(to); err != nil {
		return rootPlan{}, err
	} else if info != nil {
		dst, _, err = policy.TreeEntries(to)
		if err != nil {
			return rootPlan{}, err
		}
	}
	for key, entry := range dst {
		if entry.Mode&os.ModeSymlink != 0 {
			return rootPlan{}, fmt.Errorf("unexpected symbolic link %s", key)
		}
	}
	for key, entry := range src {
		if entry.Mode&os.ModeSymlink != 0 {
			return rootPlan{}, fmt.Errorf("unexpected symbolic link %s", key)
		}
		if old, ok := dst[key]; ok {
			if old.Mode.IsDir() && entry.Mode.IsDir() {
				continue
			}
			if old != entry {
				return rootPlan{}, fmt.Errorf("conflicting snapshot %s", key)
			}
		} else if key != "." {
			// A spelling variant may address an existing entry on a folding volume.
			if info, err := filesystem.Entry(filepath.Join(to, key)); err != nil {
				return rootPlan{}, err
			} else if info != nil {
				return rootPlan{}, fmt.Errorf("ambiguous snapshot %s", key)
			}
		}
		dst[key] = entry
	}
	return rootPlan{version, unionDigest(dst)}, nil
}

func unionDigest(entries map[string]filesystem.TreeEntry) string {
	h := sha256.New()
	for _, key := range slices.Sorted(maps.Keys(entries)) {
		if key == "." {
			continue
		}
		entry := entries[key]
		fmt.Fprintf(h, "%q %o %s\n", key, entry.Mode, entry.Digest)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (p *Catalog) checkMerge(other *Catalog) error {
	byKey := map[string][]mergeItem{}
	conflicts := map[string]bool{}
	conflict := func(a, b mergeItem) {
		conflicts[fmt.Sprintf("%s: %s", a.store, a.key)] = true
		conflicts[fmt.Sprintf("%s: %s", b.store, b.key)] = true
	}
	for _, source := range []*Catalog{p, other} {
		all := *source
		all.scope = ""
		for _, store := range all.StoreNames() {
			keys, err := all.Keys(store)
			if err != nil {
				return err
			}
			for _, key := range keys {
				dir, err := all.IsDirectory(store, key)
				if err != nil {
					return err
				}
				path, err := all.SnapshotPath(store, key, false)
				if err != nil {
					return err
				}
				item := mergeItem{store, key, path, dir}
				for _, prior := range byKey[key] {
					if dir != prior.directory {
						conflict(item, prior)
						continue
					}
					if store != prior.store {
						continue
					}
					equal, err := equalSnapshot(path, prior.path, dir)
					if err != nil {
						return err
					}
					if !equal {
						conflict(item, prior)
					}
				}
				byKey[key] = append(byKey[key], item)
			}
		}
	}
	for key, items := range byKey {
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			for _, ancestor := range byKey[parent] {
				for _, item := range items {
					if ancestor.directory || item.directory || ancestor.store == item.store {
						conflict(ancestor, item)
					}
				}
			}
		}
	}
	if len(conflicts) > 0 {
		var lines []string
		for line := range conflicts {
			lines = append(lines, line)
		}
		slices.Sort(lines)
		return fmt.Errorf("Cannot merge projects: conflicting shared paths\n  %s", strings.Join(lines, "\n  "))
	}
	return nil
}

func equalSnapshot(a, b string, dir bool) (bool, error) {
	if dir {
		var policy filesystem.PathPolicy
		x, err := policy.TreeVersion(a, false)
		if err != nil {
			return false, err
		}
		y, err := policy.TreeVersion(b, false)
		return x == y, err
	}
	x, err := os.Lstat(a)
	if err != nil {
		return false, err
	}
	y, err := os.Lstat(b)
	if err != nil {
		return false, err
	}
	if x.Mode() != y.Mode() {
		return false, nil
	}
	return filesystem.Identical(a, b)
}

func (p *Catalog) ResumeMerge() error {
	idx := &p.identity
	j := idx.Pending
	if j == nil {
		return nil
	}
	for _, name := range p.StoreNames() {
		id := p.ids[name]
		for _, root := range []string{filepath.Join(p.directory, id), p.directoryRoot(id)} {
			if err := filesystem.CheckDirectories(p.directory, root); err != nil {
				return err
			}
			from, to := filepath.Join(root, j.From), filepath.Join(root, j.To)
			key, _ := filepath.Rel(p.directory, root)
			plan, ok := j.Roots[key]
			if !ok {
				if entry, err := filesystem.Entry(from); err != nil {
					return err
				} else if entry != nil {
					return fmt.Errorf("unexpected project root at %s", from)
				}
				continue
			}
			if err := mergeRoot(p.meta, from, to, plan); err != nil {
				return fmt.Errorf("merge in store %s: %w. Retry with stowaway", name, err)
			}
		}
	}
	for _, bindings := range []map[string]string{idx.Repositories, idx.Origins} {
		for key, val := range bindings {
			if val == j.From {
				bindings[key] = j.To
			}
		}
	}
	idx.Aliases[j.From] = j.To
	idx.Pending = nil
	p.other = nil
	p.directoryIndex = nil
	return p.saveJSON(indexName, idx)
}

// Publish only absent entries. Copy whole subtrees atomically so an interrupted
// attempt never leaves a truncated file or a half-populated directory slot.
func unionTree(meta, from, to string) error {
	entries, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		src, dst := filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name())
		info, err := filesystem.Entry(dst)
		if err != nil {
			return err
		}
		if info == nil {
			if entry.IsDir() {
				err = filesystem.CopyMergeTree(meta, src, dst)
			} else if entry.Type().IsRegular() {
				err = os.Link(src, dst)
			} else {
				return fmt.Errorf("unexpected entry %s", src)
			}
			if err != nil {
				return err
			}
		} else if info.IsDir() && entry.IsDir() {
			if err := unionTree(meta, src, dst); err != nil {
				return err
			}
		} else if info.Mode().IsRegular() && entry.Type().IsRegular() {
			equal, err := equalSnapshot(src, dst, false)
			if err != nil {
				return err
			}
			if !equal {
				return fmt.Errorf("snapshot changed at %s", src)
			}
		} else {
			return fmt.Errorf("incompatible entries at %s", src)
		}
	}
	return nil
}

func mergeRoot(meta, from, to string, plan rootPlan) error {
	info, err := filesystem.Entry(from)
	if err != nil {
		return err
	}
	if info == nil {
		return fmt.Errorf("missing merge source %s", from)
	}
	if err := filesystem.CheckDirectories(filepath.Dir(to), to); err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 && filesystem.PointsTo(from, filepath.Base(to)) {
		_, err := os.Stat(to)
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("expected project directory at %s", from)
	}
	current, err := planRoot(from, to)
	if err != nil {
		return err
	}
	if current != plan {
		return fmt.Errorf("project changed since merge started at %s. Restore the original entries before retrying", from)
	}
	if err := os.MkdirAll(to, 0700); err != nil {
		return err
	}
	if err := unionTree(meta, from, to); err != nil {
		return err
	}
	var policy filesystem.PathPolicy
	after, targetVersion, err := policy.TreeEntries(to)
	if err != nil {
		return err
	}
	if unionDigest(after) != plan.Union {
		return fmt.Errorf("project changed while merging %s", to)
	}
	return filesystem.RedirectTree(meta, from, to, plan.Source, targetVersion)
}
