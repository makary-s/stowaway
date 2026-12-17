// Package catalog handles the offline transition. It must not be imported by the CLI.
package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"stowaway/internal/core"
)

type Object struct {
	Store, Key, Source       string
	Snapshot                 core.Snapshot
	Redirects                map[string]string
	defaultStore, legacyRoot string
}

var namePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*$")

func component(s string) bool {
	return fs.ValidPath(s) && s != "." && !strings.ContainsAny(s, "/\x00") && !strings.EqualFold(s, ".stowaway")
}

func decode(path string, dst any) error {
	data, err := core.Read(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data.Data))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(json.RawMessage)) != io.EOF {
		return fmt.Errorf("invalid metadata: %s", path)
	}
	return nil
}

// Check each component before opening a subtree. Never follow a project alias.
func directory(root, rel string) (bool, error) {
	for name := range strings.SplitSeq(rel, "/") {
		path := filepath.Join(root, name)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() {
			return false, fmt.Errorf("expected directory at %s", path)
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			return false, err
		}
		found := false
		for _, entry := range entries {
			if entry.Name() == name {
				found = true
				break
			}
		}
		if !found {
			return false, fmt.Errorf("ambiguous directory spelling: %s", path)
		}
		root = path
	}
	return true, nil
}

type store struct{ Name, ID string }

func stores(root, project string) ([]store, string, error) {
	meta := filepath.Join(root, ".stowaway")
	state := struct {
		Version   int
		Names     []store
		DefaultID string
	}{}
	state.DefaultID = "default"
	var physical []os.DirEntry
	ok, err := directory(root, ".stowaway")
	if err != nil {
		return nil, "", err
	}
	if ok {
		entries, err := os.ReadDir(meta)
		if err != nil {
			return nil, "", err
		}
		for _, item := range entries {
			path := filepath.Join(meta, item.Name())
			switch item.Name() {
			case "writer.lock":
				if !item.Type().IsRegular() {
					return nil, "", errors.New("invalid writer lock")
				}
			case "objects":
				if !item.IsDir() {
					return nil, "", errors.New("invalid store registry")
				}
				physical, err = os.ReadDir(path)
				if err != nil {
					return nil, "", err
				}
			case "state.json":
				state.DefaultID = ""
				if err := decode(path, &state); err != nil {
					return nil, "", err
				}
				if state.Version != 1 || state.Names == nil {
					return nil, "", errors.New("unsupported store registry")
				}
			case "projects.json":
				var idx struct {
					Version                        int
					Repositories, Origins, Aliases map[string]string
					Pending                        json.RawMessage
				}
				if err := decode(path, &idx); err != nil {
					return nil, "", err
				}
				if idx.Version != 1 || idx.Repositories == nil || idx.Origins == nil || idx.Aliases == nil || len(idx.Pending) > 0 || idx.Aliases[project] != "" {
					return nil, "", errors.New("expected a canonical project and a settled index")
				}
			default:
				return nil, "", fmt.Errorf("unknown metadata or pending v1 operation: %s", path)
			}
		}
	}
	ids, names := map[string]string{}, map[string]bool{}
	for _, s := range state.Names {
		suffix, ok := strings.CutPrefix(s.ID, ".stowaway/objects/")
		if !namePattern.MatchString(s.Name) || s.ID != "default" && (!ok || !component(suffix)) || ids[s.ID] != "" || names[s.Name] {
			return nil, "", fmt.Errorf("invalid or duplicate store %q", s.Name)
		}
		ids[s.ID] = s.Name
		names[s.Name] = true
	}
	// Even when state.json is missing, a live default store can coexist
	// with a named store whose display name we can no longer recover.
	for _, entry := range physical {
		if !entry.IsDir() || ids[".stowaway/objects/"+entry.Name()] == "" {
			return nil, "", fmt.Errorf("unregistered or invalid physical store: %q", entry.Name())
		}
	}
	if ids["default"] == "" {
		if names["default"] {
			return nil, "", errors.New("ambiguous default store")
		}
		state.Names = append(state.Names, store{"default", "default"})
		ids["default"] = "default"
	}
	if ids[state.DefaultID] == "" {
		return nil, "", errors.New("unknown default store")
	}
	return state.Names, ids[state.DefaultID], nil
}

type projectStore struct {
	name, selected, shared string
	history                map[string]string
}

func projects(v1root, legacyProject string) ([]projectStore, error) {
	if !filepath.IsAbs(v1root) || !component(legacyProject) {
		return nil, errors.New("expected an absolute v1 root and canonical project name")
	}
	info, err := os.Lstat(v1root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("expected a v1 data directory")
	}
	registry, selected, err := stores(v1root, legacyProject)
	if err != nil {
		return nil, err
	}
	var result []projectStore
	for _, s := range registry {
		rel := filepath.Join(s.ID, legacyProject)
		ok, err := directory(v1root, rel)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		store := projectStore{name: s.Name, selected: selected}
		if err := store.load(filepath.Join(v1root, rel)); err != nil {
			return nil, err
		}
		result = append(result, store)
	}
	return result, nil
}

func (s *projectStore) load(project string) error {
	entries, err := os.ReadDir(project)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		switch {
		case entry.Name() == "shared" && entry.IsDir():
			s.shared = filepath.Join(project, "shared")
		case entry.Name() == "forgotten.json" && entry.Type().IsRegular():
			var h struct {
				Version int
				Entries map[string]string
			}
			if err := decode(filepath.Join(project, entry.Name()), &h); err != nil {
				return err
			}
			if h.Version != 1 || h.Entries == nil {
				return errors.New("invalid forgotten history")
			}
			s.history = h.Entries
			for key, kind := range h.Entries {
				if cleaned, err := (core.Project{}).Key(key); err != nil || cleaned != key || kind != "file" && kind != "directory" && kind != "unknown" {
					return errors.New("invalid forgotten entry")
				}
			}
		default:
			return fmt.Errorf("unknown v1 project entry %q", entry.Name())
		}
	}
	return nil
}

func Forgotten(v1root, legacyProject string) ([]string, error) {
	stores, err := projects(v1root, legacyProject)
	if err != nil {
		return nil, err
	}
	keys := map[string]bool{}
	for _, store := range stores {
		for key := range store.history {
			keys[key] = true
		}
	}
	return slices.Sorted(maps.Keys(keys)), nil
}

func Scan(v1root, legacyProject string) ([]Object, error) {
	stores, err := projects(v1root, legacyProject)
	if err != nil {
		return nil, err
	}
	var objects []Object
	for _, store := range stores {
		if store.shared == "" {
			continue
		}
		rows, err := scanStore(store.shared, store.name, store.selected)
		if err != nil {
			return nil, err
		}
		for i := range rows {
			rows[i].legacyRoot = v1root
		}
		objects = append(objects, rows...)
	}
	return objects, nil
}

func scanStore(shared, name, selected string) ([]Object, error) {
	var objects []Object
	live := map[string]int{}
	redirects := map[string]string{}
	err := filepath.WalkDir(shared, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return fmt.Errorf("unexpected file outside a v1 slot: %s", path)
		}
		if d.Name() != ".stowaway" {
			return nil
		}
		key, err := filepath.Rel(shared, filepath.Dir(path))
		if err != nil {
			return err
		}
		if _, err = (core.Project{}).Key(key); err != nil {
			return err
		}
		contents, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		if len(contents) != 1 || contents[0].Name() != filepath.Base(key) {
			return fmt.Errorf("ambiguous v1 slot: %s", path)
		}
		leaf := filepath.Base(key)
		source := filepath.Join(path, leaf)
		snap, err := core.ReadEntry(path, leaf)
		if err != nil {
			return err
		}
		if snap.Hash == "" {
			return fmt.Errorf("vanished v1 slot: %s", path)
		}
		if snap.Link != "" {
			redirects[key] = source
			return fs.SkipDir
		}
		live[key] = len(objects)
		objects = append(objects, Object{Store: name, Key: key, Source: source, Snapshot: snap, Redirects: map[string]string{}, defaultStore: selected})
		return fs.SkipDir
	})
	if err != nil {
		return nil, err
	}
	for key := range live {
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			if _, ok := live[parent]; ok {
				return nil, fmt.Errorf("overlapping v1 objects at %s", key)
			}
		}
	}
	for key, slot := range redirects {
		link, err := os.Readlink(slot)
		if err != nil {
			return nil, err
		}
		valid := false
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			i, ok := live[parent]
			if !ok {
				continue
			}
			o := objects[i]
			child := strings.TrimPrefix(key, parent+"/")
			file, exists := o.Snapshot.Tree[child]
			expected, err := filepath.Rel(filepath.Dir(slot), filepath.Join(o.Source, child))
			if err != nil || link != expected || !exists || !file.Mode.IsRegular() {
				break
			}
			o.Redirects[key] = slot
			valid = true
			break
		}
		if !valid {
			return nil, fmt.Errorf("unresolved or unsafe redirect: %s", slot)
		}
	}
	return objects, nil
}
