package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"

	"stowaway/internal/filesystem"
)

type history struct {
	Version int               `json:"version"`
	Entries map[string]string `json:"entries"`
}

func readForgotten(root string) (map[string]string, error) {
	if err := checkLayout(root); err != nil {
		return nil, err
	}
	path := filepath.Join(root, historyName)
	f, _, err := filesystem.OpenRegular(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	dec := json.NewDecoder(f)
	dec.DisallowUnknownFields()
	var h history
	if dec.Decode(&h) != nil || dec.Decode(new(json.RawMessage)) != io.EOF || h.Version != 1 || h.Entries == nil {
		return nil, fmt.Errorf("invalid history in %s. Restore this file from backup", path)
	}
	for key, kind := range h.Entries {
		if checkAddress(root, key) != nil || (kind != "file" && kind != "directory" && kind != "unknown") {
			return nil, fmt.Errorf("invalid forgotten entry in %s", path)
		}
	}
	return h.Entries, nil
}

func writeForgotten(root string, entries map[string]string) error {
	store := filepath.Dir(root)
	dir, err := openDirectories(store, root, true)
	if err != nil {
		return err
	}
	defer dir.Close()
	f, err := os.CreateTemp(store, ".stowaway-forgotten-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := errors.Join(enc.Encode(history{1, entries}), f.Close()); err != nil {
		return err
	}
	return unix.Renameat(unix.AT_FDCWD, f.Name(), int(dir.Fd()), historyName)
}

func (p *Catalog) CheckHistory() error {
	for c := p; c != nil; c = c.other {
		for _, id := range c.ids {
			root := c.projectRoot(id)
			if err := filesystem.CheckDirectories(c.directory, root); err != nil {
				return err
			}
			if _, err := readForgotten(root); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *Catalog) ForgottenKind(store, key string) (string, error) {
	id, ok := p.ids[store]
	if !ok {
		return "", p.unknownStore(store)
	}
	root := p.projectRoot(id)
	if err := filesystem.CheckDirectories(p.directory, root); err != nil {
		return "", err
	}
	entries, err := readForgotten(root)
	if err != nil {
		return "", err
	}
	if p.other != nil {
		other, err := p.other.ForgottenKind(store, key)
		if err != nil {
			return "", err
		}
		return mergedKind(entries[key], other), nil
	}
	return entries[key], nil
}

func mergedKind(a, b string) string {
	if a == "" {
		return b
	}
	if b != "" && a != b {
		return "unknown"
	}
	return a
}

// Publish first. A stale forgotten record cannot override a live payload.
func clearForgotten(root, key string) error {
	records, err := readForgotten(root)
	if err != nil || records[key] == "" {
		return err
	}
	delete(records, key)
	return writeForgotten(root, records)
}
