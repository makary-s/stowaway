package inspection

import (
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/worktree"
)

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

type Inventory struct {
	Visible    []string
	UseDefault bool
	sources    directoryStores
	Snapshots  map[string][]string
	Paths      map[string]bool
}

func Stored(p *worktree.Tree) (*Inventory, error) {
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
		if err == nil && info != nil && (info.Mode().IsRegular() || info.IsDir()) {
			paths[key] = true
		}
	}
	return &Inventory{Visible: visible, UseDefault: useDefault, sources: sources, Snapshots: snapshots, Paths: paths}, nil
}

// Owner is the applicable store for an unlinked path.
func (inv *Inventory) Owner(key string) string {
	if len(inv.Visible) == 1 {
		return inv.Visible[0]
	}
	return inv.sources.expected(key)
}
