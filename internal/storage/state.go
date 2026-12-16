package storage

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

// Catalog owns the named stores and metadata for one working copy.
type Catalog struct {
	scope, project, directory string
	meta                      string
	state                     storageState
	ids, names                map[string]string
	entryIndex                map[string][]entry
	identity                  projectIndex
	union                     *unionJournal
	forget                    *forgetJournal
	other                     *Catalog // second project visible during merge preflight
}

func Open(directory, scope, projectID string) (*Catalog, error) {
	p := &Catalog{scope: scope, project: projectID, directory: directory, meta: filepath.Join(directory, ".stowaway")}
	if err := p.Reload(); err != nil {
		return nil, err
	}
	return p, nil
}

type namedStore struct {
	Name string `json:"name"`
	ID   string `json:"id"`
}

type storageState struct {
	Version   int          `json:"version"`
	Names     []namedStore `json:"names"`
	DefaultID string       `json:"defaultId"`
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
		state = storageState{Version: 1, Names: []namedStore{}, DefaultID: "default"}
	} else {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("Invalid storage metadata: %s", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&state); err != nil {
			return fmt.Errorf("Cannot read storage metadata %s: %w. Check the format or restore a valid backup.", path, err)
		}
		if decoder.Decode(new(json.RawMessage)) != io.EOF || state.Version != 1 || state.Names == nil {
			return fmt.Errorf("Invalid storage metadata in %s. Expected a single JSON object with version 1 and a names list. Check the file or restore a valid backup.", path)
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
	p.entryIndex = nil
	p.other = nil
	if err := p.loadIndex(); err != nil {
		return err
	}
	if err := p.loadUnion(); err != nil {
		return err
	}
	return p.loadForget()
}

func (p *Catalog) save() error {
	return p.saveJSON("state.json", p.state)
}

func (p *Catalog) saveJSON(name string, value any) error {
	data, err := json.Marshal(value)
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
	return os.Rename(f.Name(), filepath.Join(p.meta, name))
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
