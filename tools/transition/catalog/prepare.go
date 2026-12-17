package catalog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"stowaway/internal/core"
)

var uuid = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func validate(root, project string, objects []Object) error {
	if !filepath.IsAbs(root) || !namePattern.MatchString(project) || len(objects) == 0 {
		return errors.New("expected an absolute destination, project ID and live objects")
	}
	if prior := objects[0].legacyRoot; prior != "" {
		for _, pair := range [][2]string{{root, prior}, {prior, root}} {
			if rel, err := filepath.Rel(pair[0], pair[1]); err != nil || filepath.IsLocal(rel) {
				return errors.New("v1 and v2 roots must be separate")
			}
		}
	}
	seen := map[string]bool{}
	for _, o := range objects {
		key, err := (core.Project{}).Key(o.Key)
		index := o.Store + "/" + o.Key
		if err != nil || key != o.Key || !namePattern.MatchString(o.Store) || seen[index] || o.defaultStore != objects[0].defaultStore || o.legacyRoot != objects[0].legacyRoot || o.Snapshot.Hash == "" || o.Snapshot.Link != "" {
			return fmt.Errorf("invalid or duplicate object %q", index)
		}
		seen[index] = true
	}
	for key := range seen {
		for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
			if seen[parent] {
				return fmt.Errorf("overlapping objects at %s", key)
			}
		}
	}
	return nil
}

func metadata(o Object) string { return filepath.Join(o.Store, "files", o.Key, ".stowaway") }

func stage(root string, objects []Object) error {
	writeID := func(key string) error {
		id, err := core.UUID()
		if err != nil {
			return err
		}
		return core.Replace(root, key, core.Snapshot{}, core.NewSnapshot([]byte(id), 0600))
	}
	if d := objects[0].defaultStore; d != "" && d != "default" {
		if err := core.Replace(root, ".default", core.Snapshot{}, core.NewSnapshot([]byte(d), 0600)); err != nil {
			return err
		}
	}
	stores := map[string]bool{}
	for _, o := range objects {
		if !stores[o.Store] {
			if err := writeID(filepath.Join(o.Store, "id")); err != nil {
				return err
			}
			stores[o.Store] = true
		}
		meta := metadata(o)
		if err := writeID(filepath.Join(meta, "generation")); err != nil {
			return err
		}
		id, err := core.UUID()
		if err != nil {
			return err
		}
		if err = core.Replace(root, filepath.Join(meta, "live-"+id, "data"), core.Snapshot{}, o.Snapshot); err != nil {
			return err
		}
	}
	return nil
}

// The caller holds both writer locks. Build the project out of view, then
// publish once. A retry verifies an existing project without modifying it.
func Prepare(v2root, projectID string, objects []Object) (map[string]string, error) {
	if err := validate(v2root, projectID, objects); err != nil {
		return nil, err
	}
	for _, o := range objects {
		if o.Source == "" {
			continue
		}
		current, err := core.Read(filepath.Dir(o.Source), filepath.Base(o.Source))
		if err != nil {
			return nil, err
		}
		if current.Hash != o.Snapshot.Hash {
			return nil, fmt.Errorf("v1 data changed since scan: %s", o.Key)
		}
	}
	project := filepath.Join(v2root, projectID)
	if _, err := os.Lstat(project); errors.Is(err, fs.ErrNotExist) {
		if err := os.Mkdir(v2root, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		info, err := os.Lstat(v2root)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, errors.New("expected a v2 data directory")
		}
		tmp, err := os.MkdirTemp(v2root, ".transition-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmp)
		if err = stage(tmp, objects); err != nil {
			return nil, err
		}
		if _, err = inspect(tmp, objects, true); err != nil {
			return nil, err
		}
		if err = publish(tmp, project); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return inspect(project, objects, true)
}

// Targets permits edits made after switching. The caller must compare the
// returned addresses to the saved transition journal before changing a WT.
func Targets(v2root, projectID string, objects []Object) (map[string]string, error) {
	if err := validate(v2root, projectID, objects); err != nil {
		return nil, err
	}
	return inspect(filepath.Join(v2root, projectID), objects, false)
}

func inspect(project string, objects []Object, compare bool) (map[string]string, error) {
	paths := map[string]string{}
	expected := map[string]bool{}
	ids := map[string]bool{}
	readID := func(path string) error {
		if expected[path] {
			return nil
		}
		id, err := core.Read(project, path)
		if err != nil {
			return err
		}
		value := string(id.Data)
		if !uuid.MatchString(value) || ids[value] {
			return fmt.Errorf("invalid or duplicate identity %s", path)
		}
		ids[value] = true
		expected[path] = true
		return nil
	}
	if d := objects[0].defaultStore; d != "" && d != "default" {
		value, err := core.Read(project, ".default")
		if err != nil {
			return nil, err
		}
		if string(value.Data) != d {
			return nil, errors.New("changed default store")
		}
		expected[".default"] = true
	}
	for _, o := range objects {
		meta := metadata(o)
		if err := readID(filepath.Join(o.Store, "id")); err != nil {
			return nil, err
		}
		if err := readID(filepath.Join(meta, "generation")); err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(filepath.Join(project, meta))
		if err != nil {
			return nil, err
		}
		if len(entries) != 2 || entries[0].Name() != "generation" || !entries[1].IsDir() {
			return nil, fmt.Errorf("unexpected v2 layout at %s", meta)
		}
		live := entries[1].Name()
		id, ok := strings.CutPrefix(live, "live-")
		if !ok || !uuid.MatchString(id) || ids[id] {
			return nil, fmt.Errorf("invalid live ID at %s", meta)
		}
		ids[id] = true
		path := filepath.Join(meta, live, "data")
		data, err := core.Read(project, path)
		if err != nil {
			return nil, err
		}
		if data.Hash == "" || data.Mode.IsDir() != o.Snapshot.Mode.IsDir() || compare && data.Hash != o.Snapshot.Hash {
			return nil, fmt.Errorf("changed or missing v2 data at %s", path)
		}
		expected[path] = true
		paths[o.Store+"/"+o.Key] = filepath.Join(project, path)
	}
	// Reject any additional project, store or object metadata on a retry.
	for path := range expected {
		for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
			if _, ok := expected[dir]; ok {
				break
			}
			expected[dir] = false
		}
	}
	err := filepath.WalkDir(project, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == project {
			return nil
		}
		rel, err := filepath.Rel(project, path)
		if err != nil {
			return err
		}
		leaf, ok := expected[rel]
		if !ok || !leaf && !d.IsDir() {
			return fmt.Errorf("unexpected entry in v2 project: %s", path)
		}
		if leaf && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return paths, nil
}
