package storage

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"stowaway/internal/filesystem"
)

const indexName = "projects.json"
const newProject = "git%2Fproject%2Fpreview"

type projectIndex struct {
	Version      int               `json:"version"`
	Repositories map[string]string `json:"repositories"`
	Origins      map[string]string `json:"origins"`
	// Each edge corresponds to an exact relative symlink at a former project root.
	Aliases map[string]string `json:"aliases"`
	Pending *mergeJournal     `json:"pending,omitempty"`
}

var uuidPattern = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
var projectPattern = regexp.MustCompile(`^git%2Fproject%2F[a-f0-9]{32}$`)
var legacyPattern = regexp.MustCompile(`^git%2F(origin|local|common)%2F[a-f0-9]{64}$`)

func validProject(id string) bool {
	return legacyPattern.MatchString(id) || projectPattern.MatchString(id)
}

func (p *Catalog) loadIndex() error {
	path := filepath.Join(p.meta, indexName)
	if err := filesystem.RequireFile(path); os.IsNotExist(err) {
		p.identity = projectIndex{1, map[string]string{}, map[string]string{}, map[string]string{}, nil}
		return nil
	} else if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var idx projectIndex
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	invalid := fmt.Errorf("invalid project index at %s", path)
	if d.Decode(&idx) != nil || d.Decode(new(json.RawMessage)) != io.EOF || idx.Version != 1 || idx.Repositories == nil || idx.Origins == nil || idx.Aliases == nil {
		return invalid
	}
	for id, target := range idx.Repositories {
		if !uuidPattern.MatchString(id) || !validProject(target) || idx.Aliases[target] != "" {
			return invalid
		}
	}
	for origin, target := range idx.Origins {
		if !legacyPattern.MatchString(origin) || !validProject(target) || idx.Aliases[target] != "" {
			return invalid
		}
	}
	for old, target := range idx.Aliases {
		if !validProject(old) || !validProject(target) {
			return invalid
		}
		for n := 0; target != ""; n++ {
			if n >= len(idx.Aliases) {
				return invalid
			}
			target = idx.Aliases[target]
		}
	}
	if j := idx.Pending; j != nil && (j.Roots == nil || !validProject(j.From) || !validProject(j.To) || j.From == j.To || idx.Aliases[j.From] != "" || idx.Aliases[j.To] != "") {
		return invalid
	}
	p.identity = idx
	return nil
}

func (p *Catalog) ProjectID() string  { return p.project }
func (p *Catalog) MergeNeeded() bool  { return p.other != nil }
func (p *Catalog) PendingMerge() bool { return p.identity.Pending != nil }

func (p *Catalog) ProjectIDs() []string {
	ids := []string{p.project}
	if p.other != nil {
		ids = append(ids, p.other.project)
	}
	return ids
}

func (p *Catalog) legacyProject(id string) (string, error) {
	if id == "" || p.identity.Aliases[id] != "" {
		return "", nil
	}
	// A legacy path may belong to a previous occupant of the checkout.
	for _, bound := range p.identity.Repositories {
		if bound == id {
			return "", nil
		}
	}
	for store := range p.names {
		for _, root := range []string{filepath.Join(p.directory, store), p.directoryRoot(store)} {
			path := filepath.Join(root, id)
			if err := filesystem.CheckDirectories(p.directory, path); err != nil {
				return "", err
			}
			if info, err := filesystem.Entry(path); err != nil {
				return "", err
			} else if info != nil {
				return id, nil
			}
		}
	}
	return "", nil
}

func (p *Catalog) AffectedByMerge(uuid, origin, common string) bool {
	j := p.identity.Pending
	if j == nil {
		return false
	}
	for _, id := range []string{p.identity.Repositories[uuid], p.identity.Origins[origin], origin, common} {
		if id == j.From || id == j.To {
			return true
		}
	}
	return false
}

// ResolveGit is pure. A second lookup under the writer lock precedes any publication.
func (p *Catalog) ResolveGit(uuid, origin, common string) error {
	if uuid != "" && !uuidPattern.MatchString(uuid) || origin != "" && !legacyPattern.MatchString(origin) || !legacyPattern.MatchString(common) {
		return errors.New("invalid Git identity")
	}
	if p.AffectedByMerge(uuid, origin, common) {
		return errors.New("unfinished project merge. Run stowaway to resume")
	}
	p.other = nil
	p.directoryIndex = nil
	a, b := p.identity.Repositories[uuid], p.identity.Origins[origin]
	var err error
	if a == "" {
		a, err = p.legacyProject(common)
		if err != nil {
			return err
		}
	}
	if b == "" {
		b, err = p.legacyProject(origin)
		if err != nil {
			return err
		}
	}
	switch {
	case a != "":
		p.project = a
	case b != "":
		p.project = b
	default:
		p.project = newProject
	}
	if a != "" && b != "" && a != b {
		other := *p
		other.project = b
		// Attach the smaller group to the larger one. Every additional
		// symlink hop then at least doubles the group of former physical roots.
		sizes := map[string]int{}
		for old := range p.identity.Aliases {
			for p.identity.Aliases[old] != "" {
				old = p.identity.Aliases[old]
			}
			sizes[old]++
		}
		if sizes[b] > sizes[a] {
			p.project, other.project = b, a
		}
		p.other = &other
	}
	return nil
}

func (p *Catalog) KnownGit(uuid, origin string) bool {
	return !p.MergeNeeded() && uuid != "" && p.identity.Repositories[uuid] == p.project && (origin == "" || p.identity.Origins[origin] == p.project)
}

func (p *Catalog) CommitGit(uuid, origin string) error {
	if p.KnownGit(uuid, origin) {
		return nil
	}
	if p.project == newProject {
		var id [16]byte
		rand.Read(id[:])
		p.project = fmt.Sprintf("git%%2Fproject%%2F%x", id)
	}
	idx := &p.identity
	idx.Repositories[uuid] = p.project
	if origin != "" {
		idx.Origins[origin] = p.project
	}
	if p.other != nil {
		if idx.Pending != nil {
			return errors.New("finish the interrupted merge in the original repository first")
		}
		journal, err := p.planMerge()
		if err != nil {
			return err
		}
		idx.Pending = journal
	}
	if err := p.saveJSON(indexName, idx); err != nil {
		return err
	}
	if p.other != nil {
		return p.ResumeMerge()
	}
	return nil
}

// Accept only an indexed chain of exact targets. Never resolve arbitrary
// links in storage, even if they happen to end up at a managed snapshot.
func (p *Catalog) aliasTarget(root, old string) (string, error) {
	if p.identity.Aliases[old] == "" {
		return "", nil
	}
	if err := filesystem.CheckDirectories(p.directory, root); err != nil {
		return "", err
	}
	for p.identity.Aliases[old] != "" {
		want := p.identity.Aliases[old]
		got, err := os.Readlink(filepath.Join(root, old))
		if err != nil || got != want {
			return "", fmt.Errorf("invalid project alias at %s", filepath.Join(root, old))
		}
		old = want
	}
	return old, nil
}

func (p *Catalog) CanonicalTarget(target string) (string, error) {
	for id := range p.names {
		for _, root := range []string{filepath.Join(p.directory, id), p.directoryRoot(id)} {
			rel, ok := strings.CutPrefix(target, root+"/")
			if !ok {
				continue
			}
			old, rest, ok := strings.Cut(rel, "/")
			if !ok || p.identity.Aliases[old] == "" {
				continue
			}
			current, err := p.aliasTarget(root, old)
			if err != nil {
				return "", err
			}
			return filepath.Join(root, current, rest), nil
		}
	}
	return target, nil
}
