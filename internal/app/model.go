package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type project struct {
	root, project, scope, directory, meta string
	ignored                               func(string) (bool, error)
	state                                 storageState
	ids, names                            map[string]string
}

type namedStore struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type marker struct {
	Root    string `json:"root,omitempty"`
	Store   string `json:"store"`
	Project string `json:"project"`
	Key     string `json:"key"`
}

type storageState struct {
	Version   int          `json:"version"`
	Names     []namedStore `json:"names"`
	DefaultID string       `json:"defaultId"`
	Removed   []marker     `json:"removed"`
	Detached  []marker     `json:"detached"`
}

func entry(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	return info, err
}

// Resolve symlink aliases in the existing prefix, even for a new store.
func canonical(path string) (string, error) {
	path = filepath.Clean(path)
	info, err := entry(path)
	if err != nil {
		return "", err
	}
	if info != nil {
		return filepath.EvalSymlinks(path)
	}
	parent, err := canonical(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	return filepath.Join(parent, filepath.Base(path)), nil
}

func validKey(key string) error {
	if !fs.ValidPath(key) || key == "." || strings.ContainsRune(key, 0) {
		return fmt.Errorf("Invalid relative path: %s", key)
	}
	return nil
}

// Match the original encodeURIComponent plus escaping ASCII capitals on case-insensitive volumes.
func projectComponent(id string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func storeName(name string) error {
	if err := validKey(name); err != nil {
		return err
	}
	if strings.Contains(name, "/") || strings.EqualFold(name, ".stowaway") {
		return fmt.Errorf("Invalid storage name: %s", name)
	}
	return nil
}

func blockedDirectory(base, dir string) (string, error) {
	sub, err := filepath.Rel(base, dir)
	if err != nil || !filepath.IsLocal(sub) {
		return "", fmt.Errorf("Path escapes %s", base)
	}
	current := base
	for {
		info, err := entry(current)
		if err != nil || info == nil {
			return "", err
		}
		if !info.IsDir() {
			return current, nil
		}
		if sub == "." || sub == "" {
			return "", nil
		}
		var part string
		part, sub, _ = strings.Cut(sub, "/")
		current = filepath.Join(current, part)
	}
}

func checkDirectories(base, dir string) error {
	path, err := blockedDirectory(base, dir)
	if path != "" {
		return fmt.Errorf("Expected a directory: %s", path)
	}
	return err
}

func (p *project) reload() error {
	if err := checkDirectories(p.directory, p.meta); err != nil {
		return err
	}
	path := filepath.Join(p.meta, "state.json")
	info, err := entry(path)
	if err != nil {
		return err
	}
	var state storageState
	if info == nil {
		state = storageState{1, []namedStore{}, "default", []marker{}, []marker{}}
	} else {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("Invalid storage metadata: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if json.Unmarshal(data, &state) != nil || state.Version != 1 || state.Names == nil || state.Removed == nil || state.Detached == nil {
			return fmt.Errorf("Invalid storage metadata: %s", path)
		}
	}
	for i, group := range [][]marker{state.Removed, state.Detached} {
		for _, m := range group {
			if m.Store == "" || validKey(m.Project) != nil || validKey(m.Key) != nil {
				return fmt.Errorf("Invalid storage marker: %s", path)
			}
			if i == 1 && !filepath.IsAbs(m.Root) {
				return fmt.Errorf("Invalid worktree marker: %s", path)
			}
		}
	}
	ids, names := map[string]string{}, map[string]string{}
	for _, s := range state.Names {
		if err := storeName(s.Name); err != nil {
			return err
		}
		if err := storeName(strings.TrimPrefix(s.ID, ".stowaway/objects/")); err != nil {
			return err
		}
		if ids[s.Name] != "" || names[s.ID] != "" {
			return fmt.Errorf("Duplicate storage metadata.")
		}
		ids[s.Name], names[s.ID] = s.ID, s.Name
	}
	dirs, err := os.ReadDir(p.directory)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Stores predating state.json retain their physical directory name as ID.
	legacy := []string{"default"}
	for _, dir := range dirs {
		name := dir.Name()
		if !dir.IsDir() || strings.EqualFold(name, ".stowaway") {
			continue
		}
		if name != "default" && strings.EqualFold(name, "default") && names["default"] == "" {
			def, err := entry(filepath.Join(p.directory, "default"))
			if err != nil {
				return err
			}
			candidate, err := dir.Info()
			if err != nil {
				return err
			}
			if def != nil && os.SameFile(def, candidate) {
				return fmt.Errorf("Storage directory aliases the reserved physical name default: %s", name)
			}
		}
		legacy = append(legacy, name)
	}
	for _, name := range legacy {
		if names[name] != "" {
			continue
		}
		if ids[name] != "" {
			return fmt.Errorf("Ambiguous storage name: %s", name)
		}
		names[name], ids[name] = name, name
	}
	if names[state.DefaultID] == "" {
		return fmt.Errorf("Unknown default storage.")
	}
	p.state, p.ids, p.names = state, ids, names
	return nil
}

func (p *project) save() error {
	data, err := json.Marshal(p.state)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(p.meta, "save-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(p.meta, "state.json"))
}

func (p *project) stores() []string     { return slices.Sorted(maps.Keys(p.ids)) }
func (p *project) defaultStore() string { return p.names[p.state.DefaultID] }
func (p *project) storeDir(name string) (string, error) {
	id, ok := p.ids[name]
	if !ok {
		return "", fmt.Errorf("Unknown storage: %s", name)
	}
	path := filepath.Join(p.directory, id)
	return path, checkDirectories(p.directory, path)
}

func (p *project) inScope(key string) bool {
	return p.scope == "" || strings.HasPrefix(key, p.scope+"/")
}

func (p *project) keys(name string) ([]string, error) {
	store, err := p.storeDir(name)
	if err != nil {
		return nil, err
	}
	base := filepath.Join(store, p.project)
	if err := checkDirectories(store, base); err != nil {
		return nil, err
	}
	prefix := filepath.Join(base, p.scope)
	blocked, err := blockedDirectory(base, prefix)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	if blocked != "" {
		// A file in another store can occupy the path of a working directory.
		info, err := os.Lstat(blocked)
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("Expected a snapshot directory: %s", blocked)
		}
	} else {
		err = filepath.WalkDir(prefix, func(path string, d fs.DirEntry, err error) error {
			if path == prefix && os.IsNotExist(err) {
				return nil
			}
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if !d.Type().IsRegular() {
				return fmt.Errorf("Unexpected non-regular snapshot: %s", path)
			}
			key, err := filepath.Rel(base, path)
			if err != nil {
				return err
			}
			keys[key] = true
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	for _, m := range p.state.Removed {
		if m.Project == p.project && m.Store == p.ids[name] && p.inScope(m.Key) {
			keys[m.Key] = true
		}
	}
	return slices.Sorted(maps.Keys(keys)), nil
}

func (p *project) linkedStore(key string) (string, error) {
	if err := validKey(key); err != nil {
		return "", err
	}
	path := filepath.Join(p.root, key)
	if blocked, err := blockedDirectory(p.root, filepath.Dir(path)); err != nil || blocked != "" {
		return "", err
	}
	info, err := entry(path)
	if err != nil || info == nil || info.Mode()&os.ModeSymlink == 0 {
		return "", err
	}
	target, err := os.Readlink(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(path), target)
	}
	target = filepath.Clean(target)
	if !strings.HasSuffix(target, "/"+p.project+"/"+key) {
		return "", nil
	}
	parent, err := canonical(filepath.Dir(target))
	if err != nil {
		return "", err
	}
	normalized := filepath.Join(parent, filepath.Base(target))
	for id, name := range p.names {
		if normalized != filepath.Join(p.directory, id, p.project, key) {
			continue
		}
		if err := checkDirectories(p.directory, parent); err != nil {
			return "", err
		}
		snapshot, err := entry(normalized)
		if err != nil {
			return "", err
		}
		if snapshot != nil && snapshot.Mode().IsRegular() {
			return name, nil
		}
	}
	return "", nil
}

func (p *project) allKeys() ([]string, error) {
	set := map[string]bool{}
	for _, name := range p.stores() {
		keys, err := p.keys(name)
		if err != nil {
			return nil, err
		}
		for _, k := range keys {
			set[k] = true
		}
	}
	return slices.Sorted(maps.Keys(set)), nil
}

func (p *project) connected() ([]string, error) {
	keys, err := p.allKeys()
	if err != nil {
		return nil, err
	}
	set := map[string]bool{}
	for _, key := range keys {
		owner, err := p.linkedStore(key)
		if err != nil {
			return nil, err
		}
		if owner != "" {
			set[owner] = true
		}
	}
	return slices.Sorted(maps.Keys(set)), nil
}

func (p *project) removed(name, key string) bool {
	return slices.Contains(p.state.Removed, marker{Store: p.ids[name], Project: p.project, Key: key})
}

func (p *project) markRemoved(name, key string, flag bool) error {
	if err := validKey(key); err != nil {
		return err
	}
	if p.ids[name] == "" {
		return fmt.Errorf("Unknown storage: %s", name)
	}
	if p.removed(name, key) == flag {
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

func (p *project) finishPrune(name, key string) error {
	m := marker{Store: p.ids[name], Project: p.project, Key: key}
	p.state.Removed = slices.DeleteFunc(p.state.Removed, func(x marker) bool { return x == m })
	m.Root = p.root
	p.state.Detached = slices.DeleteFunc(p.state.Detached, func(x marker) bool { return x == m })
	return p.save()
}

func (p *project) listDetached() ([]string, error) {
	var keys []string
	for _, m := range p.state.Detached {
		if m.Root != p.root || m.Project != p.project || !p.inScope(m.Key) {
			continue
		}
		name := p.names[m.Store]
		if name == "" || p.removed(name, m.Key) {
			continue
		}
		store, err := p.storeDir(name)
		if err != nil {
			return nil, err
		}
		snap := filepath.Join(store, p.project, m.Key)
		if err := checkDirectories(p.directory, filepath.Dir(snap)); err != nil {
			return nil, err
		}
		info, err := entry(snap)
		if err != nil {
			return nil, err
		}
		if info != nil && info.Mode().IsRegular() {
			keys = append(keys, m.Key)
		}
	}
	return keys, nil
}

func (p *project) detachedIndex(key string) int {
	return slices.IndexFunc(p.state.Detached, func(x marker) bool { return x.Root == p.root && x.Project == p.project && x.Key == key })
}
func (p *project) detached(key string) bool { return p.detachedIndex(key) >= 0 }
func (p *project) detachedStore(key string) string {
	i := p.detachedIndex(key)
	if i < 0 {
		return ""
	}
	return p.names[p.state.Detached[i].Store]
}

func (p *project) markDetached(key string, flag bool, store string) error {
	if err := validKey(key); err != nil {
		return err
	}
	if p.detached(key) == flag {
		return nil
	}
	if flag {
		if store == "" {
			store = p.defaultStore()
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

func (p *project) create(name, original string) error {
	if err := storeName(name); err != nil {
		return err
	}
	if p.ids[name] != "" {
		return fmt.Errorf("Storage already exists: %s", name)
	}
	objects := filepath.Join(p.meta, "objects")
	if err := checkDirectories(p.meta, objects); err != nil {
		return err
	}
	if err := os.MkdirAll(objects, 0700); err != nil {
		return err
	}
	target, err := os.MkdirTemp(objects, "store-")
	if err != nil {
		return err
	}
	published := false
	defer func() {
		if !published {
			os.RemoveAll(target)
		}
	}()
	id, err := filepath.Rel(p.directory, target)
	if err != nil {
		return err
	}
	if original != "" {
		source, err := p.storeDir(original)
		if err != nil {
			return err
		}
		if err := copyStoreTree(source, target); err != nil {
			return err
		}
		for _, m := range p.state.Removed {
			if m.Store == p.ids[original] {
				m.Store = id
				p.state.Removed = append(p.state.Removed, m)
			}
		}
	}
	p.state.Names = append(p.state.Names, namedStore{name, id})
	if err := p.save(); err != nil {
		return err
	}
	published = true
	return p.reload()
}

func (p *project) rename(from, to string) error {
	if err := storeName(to); err != nil {
		return err
	}
	id := p.ids[from]
	if id == "" {
		return fmt.Errorf("Unknown storage: %s", from)
	}
	if from == to {
		return nil
	}
	if p.ids[to] != "" {
		return fmt.Errorf("Storage already exists: %s", to)
	}
	p.state.Names = slices.DeleteFunc(p.state.Names, func(s namedStore) bool { return s.ID == id })
	p.state.Names = append(p.state.Names, namedStore{to, id})
	if err := p.save(); err != nil {
		return err
	}
	return p.reload()
}

func (p *project) setDefault(name string) error {
	id := p.ids[name]
	if id == "" {
		return fmt.Errorf("Unknown storage: %s", name)
	}
	p.state.DefaultID = id
	return p.save()
}

func copyStoreTree(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if path == from && os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if path == from {
			return nil
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		target := filepath.Join(to, rel)
		if d.IsDir() {
			return os.Mkdir(target, 0700)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("Cannot clone non-regular snapshot: %s", path)
		}
		return copyNew(path, target)
	})
}
