package storage

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/filesystem"
)

const unionName = "union.json"

type unionJournal struct {
	Project string   `json:"project"`
	Store   string   `json:"store"`
	Key     string   `json:"key"`
	Work    string   `json:"work"`
	Forced  bool     `json:"forced"`
	Files   []string `json:"files"`
	filesystem.UnionRecord
}

func (p *Catalog) loadUnion() error {
	p.union = nil
	path := filepath.Join(p.meta, unionName)
	f, _, err := filesystem.OpenRegular(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	var j unionJournal
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	if decoder.Decode(&j) != nil || decoder.Decode(new(json.RawMessage)) != io.EOF ||
		storeName(j.Project) != nil || p.names[j.Store] == "" || validEntryKey(j.Key) != nil ||
		!filepath.IsAbs(j.Work) || filepath.Clean(j.Work) != j.Work ||
		len(j.Files) == 0 || !slices.IsSorted(j.Files) || len(j.Local) != 64 || len(j.Shared) != 64 || len(j.Result) != 64 {
		return fmt.Errorf("invalid directory merge journal %s", path)
	}
	p.union = &j
	return nil
}

func (p *Catalog) UnionPending() bool {
	return p.forget != nil && slices.Contains(p.ProjectIDs(), p.forget.Project) || p.union != nil && slices.Contains(p.ProjectIDs(), p.union.Project)
}

func (p *Catalog) CheckProjectUnion() error {
	if !p.UnionPending() {
		return nil
	}
	return p.CheckUnion()
}

func (p *Catalog) CheckUnion() error {
	if p.forget != nil {
		return fmt.Errorf("unfinished --forget for %s. Run stowaway in that project to resume", p.forget.Key)
	}
	if p.union == nil {
		return nil
	}
	return fmt.Errorf("unfinished --merge for %s. Run stowaway in the original working copy to resume", p.union.Work)
}

func (p *Catalog) unionWriter(j unionJournal) filesystem.UnionJournal {
	return filesystem.UnionJournal{
		Save: func(record filesystem.UnionRecord) error {
			next := j
			next.UnionRecord = record
			if err := p.saveJSON(unionName, next); err != nil {
				return err
			}
			p.union = &next
			return nil
		},
		Publish: func(from, to string) error { return moveSlot(p.directory, from, to) },
		Commit: func() error {
			if err := clearForgotten(filepath.Join(p.directory, j.Store, j.Project), j.Key); err != nil {
				return err
			}
			return p.clearUnion()
		},
	}
}

func (p *Catalog) clearUnion() error {
	if err := os.Remove(filepath.Join(p.meta, unionName)); err != nil {
		return err
	}
	p.union = nil
	p.entryIndex = nil
	return nil
}

// Resume only in the original checkout. Never use a path from the journal
// as authority to replace an entry outside the current working tree.
func (p *Catalog) ResumeUnion(root string, policy filesystem.PathPolicy, check func(string, bool) error) error {
	j := p.union
	if !p.UnionPending() {
		return nil
	}

	if err := p.CheckHistory(); err != nil {
		return err
	}
	if p.forget != nil {
		return p.resumeForget(policy)
	}
	work, err := filesystem.CheckedPath(root, j.Key, false)
	if err != nil {
		return err
	}
	if work != j.Work {
		return p.CheckUnion()
	}
	if err := policy.Check(j.Key); err != nil {
		return err
	}
	project := filepath.Join(p.directory, j.Store, j.Project)
	content := entryContent(project, j.Key)
	if err := filesystem.CheckDirectories(p.directory, filepath.Dir(content)); err != nil {
		return err
	}
	if e, err := readEntry(filepath.Dir(content), j.Key); err != nil && !os.IsNotExist(err) {
		return err
	} else if e.file || e.redirect {
		return fmt.Errorf("unexpected file at %s", j.Key)
	}
	files := make(map[string]string)
	for _, rel := range j.Files {
		if validEntryKey(rel) != nil || files[rel] != "" {
			return fmt.Errorf("invalid merge file %q", rel)
		}
		key := filepath.Join(j.Key, rel)
		slot := entrySlot(project, key)
		if err := filesystem.CheckDirectories(p.directory, slot); err != nil {
			return err
		}
		if _, err := readEntry(slot, key); err != nil {
			return err
		}
		files[rel] = entryContent(project, key)
	}
	if !filesystem.PointsTo(work, content) {
		if err := check(j.Key, j.Forced); err != nil {
			return err
		}
	}
	if err := policy.ResumeUnion(work, files, content, p.meta, j.UnionRecord, p.unionWriter(*j)); err != nil {
		return fmt.Errorf("cannot resume --merge for %s: %w. Back up edits, restore the original versions and retry. Keep %s", work, err, filepath.Join(p.meta, unionName))
	}
	return nil
}
