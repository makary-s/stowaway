package storage

import (
	"fmt"
	"path/filepath"
	"slices"

	"stowaway/internal/filesystem"
)

func (p *Catalog) Removed(name, key string) bool {
	return slices.Contains(p.state.Removed, marker{Store: p.ids[name], Project: p.project, Key: key})
}

func (p *Catalog) MarkRemoved(name, key string, flag bool) error {
	if err := filesystem.ValidKey(key); err != nil {
		return err
	}
	if p.ids[name] == "" {
		return fmt.Errorf("Unknown storage: %s", name)
	}
	if p.Removed(name, key) == flag {
		return nil
	}
	m := marker{Store: p.ids[name], Project: p.project, Key: key}
	if flag {
		p.state.Removed = append(p.state.Removed, m)
	} else {
		p.state.Removed = slices.DeleteFunc(p.state.Removed, func(x marker) bool { return x == m })
	}
	return p.save()
}

func (p *Catalog) FinishPrune(name, key string) error {
	m := marker{Store: p.ids[name], Project: p.project, Key: key}
	p.state.Removed = slices.DeleteFunc(p.state.Removed, func(x marker) bool { return x == m })
	m.Root = p.root
	p.state.Detached = slices.DeleteFunc(p.state.Detached, func(x marker) bool { return x == m })
	return p.save()
}

func (p *Catalog) ListDetached() ([]string, error) {
	var keys []string
	for _, m := range p.state.Detached {
		if m.Root != p.root || m.Project != p.project || !p.inScope(m.Key) {
			continue
		}
		name := p.names[m.Store]
		if name == "" || p.Removed(name, m.Key) {
			continue
		}
		store, err := p.StoreDir(name)
		if err != nil {
			return nil, err
		}
		snap := filepath.Join(store, p.project, m.Key)
		if err := filesystem.CheckDirectories(p.directory, filepath.Dir(snap)); err != nil {
			return nil, err
		}
		info, err := filesystem.Entry(snap)
		if err != nil {
			return nil, err
		}
		if info != nil && info.Mode().IsRegular() {
			keys = append(keys, m.Key)
		}
	}
	return keys, nil
}

func (p *Catalog) detachedIndex(key string) int {
	return slices.IndexFunc(p.state.Detached, func(x marker) bool { return x.Root == p.root && x.Project == p.project && x.Key == key })
}

func (p *Catalog) Detached(key string) bool { return p.detachedIndex(key) >= 0 }
func (p *Catalog) DetachedStore(key string) string {
	i := p.detachedIndex(key)
	if i < 0 {
		return ""
	}
	return p.names[p.state.Detached[i].Store]
}

func (p *Catalog) MarkDetached(key string, flag bool, store string) error {
	if err := filesystem.ValidKey(key); err != nil {
		return err
	}
	if p.Detached(key) == flag {
		return nil
	}
	if flag {
		if store == "" {
			store = p.DefaultStore()
		}
		id := p.ids[store]
		if id == "" {
			return fmt.Errorf("Unknown storage: %s", store)
		}
		p.state.Detached = append(p.state.Detached, marker{p.root, id, p.project, key})
	} else {
		p.state.Detached = slices.DeleteFunc(p.state.Detached, func(x marker) bool { return x.Root == p.root && x.Project == p.project && x.Key == key })
	}
	return p.save()
}
