package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/filesystem"
)

func (p *Catalog) forgetRoot(store, key, snap string) (string, error) {
	id := p.ids[store]
	root := p.projectRoot(id)
	if id == "" || validEntryKey(key) != nil || snap != entryContent(root, key) {
		return "", fmt.Errorf("invalid shared path for %s", key)
	}
	if err := exactDirectories(p.directory, filepath.Dir(snap), false); err != nil {
		return "", err
	}
	return root, nil
}

func (p *Catalog) ForgetFile(store, key, snap string, info os.FileInfo, kept string) error {
	root, err := p.forgetRoot(store, key, snap)
	if err != nil {
		return err
	}
	records, err := readForgotten(root)
	if err != nil {
		return err
	}
	var policy filesystem.PathPolicy
	version, err := policy.TreeVersion(filepath.Dir(snap), false)
	if err != nil {
		return err
	}
	records[key] = "file"
	if err := writeForgotten(root, records); err != nil {
		return err
	}
	return p.removeSlot(root, key, func(path string) error {
		current, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !current.Mode().IsRegular() || !os.SameFile(info, current) || info.Mode() != current.Mode() || info.Size() != current.Size() || !info.ModTime().Equal(current.ModTime()) {
			return fmt.Errorf("shared file changed: %s", key)
		}
		if got, err := policy.TreeVersion(filepath.Dir(path), false); err != nil || got != version {
			return errors.Join(err, fmt.Errorf("shared file changed: %s", key))
		}
		if kept != "" {
			same, err := filesystem.Identical(path, kept)
			if err != nil {
				return err
			}
			if !same {
				return fmt.Errorf("local copy changed: %s", key)
			}
		}
		return nil
	})
}

const forgetName = "forget.json"

// Only a directory with old --merge redirects needs a multi-slot journal.
type forgetJournal struct {
	Project   string   `json:"project"`
	Store     string   `json:"store"`
	Key       string   `json:"key"`
	Version   string   `json:"version"`
	Redirects []string `json:"redirects"`
}

func (p *Catalog) loadForget() error {
	p.forget = nil
	path := filepath.Join(p.meta, forgetName)
	f, _, err := filesystem.OpenRegular(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var j forgetJournal
	if dec.Decode(&j) != nil || dec.Decode(new(json.RawMessage)) != io.EOF || p.union != nil ||
		storeName(j.Project) != nil || p.names[j.Store] == "" || validEntryKey(j.Key) != nil || len(j.Version) != 64 || len(j.Redirects) == 0 || !slices.IsSorted(j.Redirects) {
		return fmt.Errorf("invalid forget journal %s", path)
	}
	for i, key := range j.Redirects {
		if validEntryKey(key) != nil || !strings.HasPrefix(key, j.Key+"/") || i > 0 && key == j.Redirects[i-1] {
			return fmt.Errorf("invalid redirect in %s", path)
		}
	}
	p.forget = &j
	return nil
}

func (p *Catalog) ForgetDirectory(store, key, snap, version string, policy filesystem.PathPolicy) error {
	if err := p.CheckUnion(); err != nil {
		return err
	}
	root, err := p.forgetRoot(store, key, snap)
	if err != nil {
		return err
	}
	items, err := p.entries(store)
	if err != nil {
		return err
	}
	records, err := readForgotten(root)
	if err != nil {
		return err
	}
	j := forgetJournal{Project: p.project, Store: p.ids[store], Key: key, Version: version}
	records[key] = "directory"
	for _, e := range items {
		if e.redirect && strings.HasPrefix(e.key, key+"/") {
			j.Redirects = append(j.Redirects, e.key)
			records[e.key] = "file"
		}
	}
	if err := writeForgotten(root, records); err != nil {
		return err
	}
	if len(j.Redirects) == 0 {
		return p.removeSlot(root, key, j.checkTree(policy))
	}
	slices.Sort(j.Redirects)
	if err := p.saveJSON(forgetName, j); err != nil {
		return err
	}
	p.forget = &j
	return p.resumeForget(policy)
}

func (j *forgetJournal) checkTree(policy filesystem.PathPolicy) func(string) error {
	return func(path string) error {
		version, err := policy.TreeVersion(path, false)
		if err != nil {
			return err
		}
		if version != j.Version {
			return errors.New("shared directory changed during removal")
		}
		return nil
	}
}

func (p *Catalog) resumeForget(policy filesystem.PathPolicy) error {
	j := p.forget
	root := filepath.Join(p.directory, j.Store, j.Project)
	if err := policy.Check(j.Key); err != nil {
		return err
	}
	if err := exactDirectories(p.directory, root, false); err != nil {
		return err
	}
	records, err := readForgotten(root)
	if err != nil {
		return err
	}
	if records[j.Key] != "directory" {
		return errors.New("missing directory history for interrupted --forget")
	}
	items, err := projectEntries(root)
	if err != nil {
		return err
	}
	active := false
	remaining := map[string]string{}
	for _, e := range items {
		if e.key == j.Key {
			if !e.dir {
				return fmt.Errorf("directory replaced during --forget: %s", e.key)
			}
			active = true
		} else if rel, child := strings.CutPrefix(e.key, j.Key+"/"); child {
			if !e.redirect || !slices.Contains(j.Redirects, e.key) {
				return fmt.Errorf("unexpected entry during --forget: %s", e.key)
			}
			target, err := filepath.Rel(entrySlot(root, e.key), filepath.Join(entryContent(root, j.Key), rel))
			if err != nil {
				return err
			}
			if !filesystem.PointsTo(entryContent(root, e.key), target) {
				return fmt.Errorf("redirect changed: %s", e.key)
			}
			remaining[e.key] = target
		}
	}
	for _, key := range j.Redirects {
		if records[key] != "file" {
			return fmt.Errorf("missing redirect history for %s", key)
		}
	}
	if active {
		check := j.checkTree(policy)
		if err := check(entryContent(root, j.Key)); err != nil {
			return err
		}
		for _, key := range j.Redirects {
			if target, ok := remaining[key]; ok {
				err := p.removeSlot(root, key, func(path string) error {
					if !filesystem.PointsTo(path, target) {
						return fmt.Errorf("redirect changed: %s", key)
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
		}
		if err := p.removeSlot(root, j.Key, check); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(p.meta, forgetName)); err != nil {
		return err
	}
	p.forget = nil
	return nil
}
