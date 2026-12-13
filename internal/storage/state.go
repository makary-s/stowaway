package storage

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

// Catalog owns the named stores and metadata for one working copy.
type Catalog struct {
	root, scope, project, directory string
	meta                            string
	state                           storageState
	ids, names                      map[string]string
}

func Open(directory, root, scope, projectID string) (*Catalog, error) {
	p := &Catalog{root: root, scope: scope, project: projectID, directory: directory, meta: filepath.Join(directory, ".stowaway")}
	if err := p.Reload(); err != nil {
		return nil, err
	}
	return p, nil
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

func storeName(name string) error {
	if err := filesystem.ValidKey(name); err != nil {
		return err
	}
	if strings.Contains(name, "/") || strings.EqualFold(name, ".stowaway") {
		return fmt.Errorf("Invalid storage name: %s", name)
	}
	return nil
}

func (p *Catalog) Reload() error {
	if err := filesystem.CheckDirectories(p.directory, p.meta); err != nil {
		return err
	}
	path := filepath.Join(p.meta, "state.json")
	info, err := filesystem.Entry(path)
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
			if m.Store == "" || filesystem.ValidKey(m.Project) != nil || filesystem.ValidKey(m.Key) != nil {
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
		if s.ID != "default" {
			id, ok := strings.CutPrefix(s.ID, ".stowaway/objects/")
			if !ok || storeName(id) != nil {
				return fmt.Errorf("Invalid storage ID: %s", s.ID)
			}
		}
		if ids[s.Name] != "" || names[s.ID] != "" {
			return fmt.Errorf("Duplicate storage metadata.")
		}
		ids[s.Name], names[s.ID] = s.ID, s.Name
	}
	// A case-insensitive lookup must not adopt a directory named "Default".
	if info, err := filesystem.Entry(filepath.Join(p.directory, "default")); err != nil {
		return err
	} else if info != nil {
		dirs, err := os.ReadDir(p.directory)
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(dirs, func(d os.DirEntry) bool { return d.Name() == "default" }) {
			return fmt.Errorf("Storage directory aliases the reserved physical name default.")
		}
	}
	// The initial store can be used before the first metadata write.
	// Renaming it changes its display name but preserves its physical ID.
	if names["default"] == "" {
		if ids["default"] != "" {
			return fmt.Errorf("Ambiguous storage name: default")
		}
		names["default"], ids["default"] = "default", "default"
	}
	if names[state.DefaultID] == "" {
		return fmt.Errorf("Unknown default storage.")
	}
	p.state, p.ids, p.names = state, ids, names
	return nil
}

func (p *Catalog) save() error {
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

func (p *Catalog) StoreNames() []string { return slices.Sorted(maps.Keys(p.ids)) }
func (p *Catalog) DefaultStore() string { return p.names[p.state.DefaultID] }

func (p *Catalog) unknownStore(name string) error {
	return fmt.Errorf("Unknown storage: %s. Available stores: %s", name, strings.Join(p.StoreNames(), ", "))
}

func (p *Catalog) StoreDir(name string) (string, error) {
	id, ok := p.ids[name]
	if !ok {
		return "", p.unknownStore(name)
	}
	path := filepath.Join(p.directory, id)
	return path, filesystem.CheckDirectories(p.directory, path)
}
