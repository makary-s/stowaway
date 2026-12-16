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
		root := filepath.Join(p.directory, id)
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
		j.Roots[id] = plan.rootPlan
	}
	return j, nil
}

// A project contains internal .stowaway markers. Scan each slot from the
// marker down so the ordinary tree policy still protects every payload.
type projectImage struct {
	slots     map[string]string
	forgotten map[string]string
	redirects map[string]string
}

func inspectProject(root string) (projectImage, error) {
	var image projectImage
	// A successful merge removes the old project root. Refuse to discard
	// anything outside the recognized layout, including interrupted writes.
	for _, dir := range []string{"", "v2"} {
		path := filepath.Join(root, dir)
		if err := exactDirectories(filepath.Dir(root), path, false); err != nil {
			return image, err
		}
		items, err := os.ReadDir(path)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return image, err
		}
		for _, item := range items {
			switch filepath.Join(dir, item.Name()) {
			case "v2", "v2/entries":
				if item.IsDir() {
					continue
				}
			case "v2/forgotten.json":
				if item.Type().IsRegular() {
					continue
				}
			}
			return image, fmt.Errorf("unexpected project data: %s", filepath.Join(path, item.Name()))
		}
	}
	entries, err := projectEntries(root)
	if err != nil {
		return image, err
	}
	image.forgotten, err = readForgotten(root)
	if err != nil {
		return image, err
	}
	image.slots = make(map[string]string, len(entries))
	image.redirects = make(map[string]string)
	var policy filesystem.PathPolicy
	for _, e := range entries {
		slot := entrySlot(root, e.key)
		version, err := policy.TreeVersion(slot, e.redirect)
		if err != nil {
			return image, err
		}
		image.slots[e.key] = version
		if e.redirect {
			// projectEntries has validated this relative redirect. Recheck
			// its text while copying the slot, never follow it.
			path := entryContent(root, e.key)
			link, err := os.Readlink(path)
			if err != nil {
				return image, err
			}
			image.redirects[path] = link
		}
	}
	return image, nil
}

func (image projectImage) digest() string {
	h := sha256.New()
	for _, key := range slices.Sorted(maps.Keys(image.slots)) {
		fmt.Fprintf(h, "slot %q %s\n", key, image.slots[key])
	}
	for _, key := range slices.Sorted(maps.Keys(image.forgotten)) {
		fmt.Fprintf(h, "forgotten %q %s\n", key, image.forgotten[key])
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

type projectMerge struct {
	rootPlan
	add       []mergeSlot
	redirects map[string]string
	previous  map[string]string
	forgotten map[string]string
}

type mergeSlot struct {
	key, version string
}

// A retry can see a partially copied destination. Bind recovery to the
// complete source and the exact union, including the forgotten-path history.
func planRoot(from, to string) (projectMerge, error) {
	var plan projectMerge
	src, err := inspectProject(from)
	if err != nil {
		return plan, err
	}
	dst, err := inspectProject(to)
	if err != nil {
		return plan, err
	}
	plan.Source = src.digest()
	plan.redirects = src.redirects
	// Parents sort before descendants. Publish a directory before any
	// individual redirects into it so an interrupted merge remains readable.
	for _, key := range slices.Sorted(maps.Keys(src.slots)) {
		if previous, ok := dst.slots[key]; ok {
			if previous != src.slots[key] {
				return plan, fmt.Errorf("conflicting snapshot %s", key)
			}
			continue
		}
		if err := checkAddress(to, key); err != nil {
			return plan, err
		}
		if err := exactDirectories(to, entrySlot(to, key), false); err != nil {
			return plan, err
		}
		dst.slots[key] = src.slots[key]
		plan.add = append(plan.add, mergeSlot{key, src.slots[key]})
	}
	plan.previous = maps.Clone(dst.forgotten)
	for key, kind := range src.forgotten {
		if other, ok := dst.forgotten[key]; ok && other != kind {
			kind = "unknown"
		}
		dst.forgotten[key] = kind
	}
	for key := range dst.slots {
		delete(dst.forgotten, key)
	}
	plan.forgotten = dst.forgotten
	plan.Union = dst.digest()
	return plan, nil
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
		root := filepath.Join(p.directory, id)
		if err := filesystem.CheckDirectories(p.directory, root); err != nil {
			return err
		}
		from, to := filepath.Join(root, j.From), filepath.Join(root, j.To)
		plan, ok := j.Roots[id]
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
	p.entryIndex = nil
	return p.saveJSON(indexName, idx)
}

func checkProject(version string) func(string) error {
	return func(root string) error {
		image, err := inspectProject(root)
		if err != nil {
			return err
		}
		if image.digest() != version {
			return fmt.Errorf("project changed while merging %s", root)
		}
		return nil
	}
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
	if current.rootPlan != plan {
		return fmt.Errorf("project changed since merge started at %s. Restore the original entries before retrying", from)
	}
	if err := exactDirectories(filepath.Dir(to), to, true); err != nil {
		return err
	}
	for _, slot := range current.add {
		dst := entrySlot(to, slot.key)
		if err := exactDirectories(to, filepath.Dir(dst), true); err != nil {
			return err
		}
		publish := func(stage string) error { return moveSlot(filepath.Dir(meta), stage, dst) }
		if err := filesystem.CopyMergeTree(meta, entrySlot(from, slot.key), slot.version, current.redirects, publish); err != nil {
			return err
		}
	}
	if !maps.Equal(current.previous, current.forgotten) {
		previous, err := readForgotten(to)
		if err != nil {
			return err
		}
		if !maps.Equal(previous, current.previous) {
			return fmt.Errorf("forgotten paths changed while merging %s", to)
		}
		if err := writeForgotten(to, current.forgotten); err != nil {
			return err
		}
	}
	checkUnion := checkProject(plan.Union)
	if err := checkUnion(to); err != nil {
		return err
	}
	return filesystem.RedirectTree(meta, from, to, checkProject(plan.Source), checkUnion)
}
