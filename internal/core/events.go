package core

import (
	"errors"
	"path/filepath"
	"strings"
)

// Notice is the complete report for hooks and agents. Never include a path,
// a provider diagnostic, a diff or a value from a managed file.
type Notice struct {
	SchemaVersion int `json:"schemaVersion"`
	Modified      int `json:"modified"`
	Conflicts     int `json:"conflicts"`
	Unavailable   int `json:"unavailable"`
}

type arrival struct {
	project Project
	id      string
}

func (s session) checkArrival() error {
	a := s.arrival
	if a == nil {
		return nil
	}
	if s.Project != a.project || s.wt != a.id {
		return errors.New("working copy changed")
	}
	id, err := identifier(s.State, "id", false)
	if err != nil || id != s.wt {
		return errors.New("working copy disconnected")
	}
	if err := s.verifyAddress(); err != nil {
		return err
	}
	cfg, err := Effective(s.Project)
	if err != nil || cfg.Mode != "auto" {
		return errors.New("automatic restore disabled")
	}
	return nil
}
func (s session) verifyAddress() error {
	if id := s.wt; id != "" {
		dir, e := cacheDir(s.ID)
		if e != nil {
			return e
		}
		entry, e := Read(dir, id)
		if e != nil {
			return e
		}
		if entry.Hash != "" {
			c := candidate(id, entry)
			if c.Problem != "" {
				return errors.New("ambiguous working copy")
			}
			if c.Root != s.Root {
				// Mark a duplicate under the cache lock before either copy can receive.
				if e := checkAddress(s.Project, id, false); e != nil {
					return e
				}
			}
		}
	}
	return nil
}

// Only the opt-in creation hook may request an initial pull. Entry never
// discovers new files to publish or attempts to replay a merge.
func Event(cwd, kind string, evidence ...string) Notice {
	return inspectEvent(cwd, kind, evidence, nil)
}

type Decoration struct {
	Available []string `json:"actions"`
	Live      bool     `json:"live,omitempty"`
	Path      string   `json:"path"`
	Store     string   `json:"store"`
	Strategy  string   `json:"strategy"`
	Status    string   `json:"status"`
}

type EditorReport struct {
	Notice
	Decorations []Decoration `json:"decorations"`
}

// Editor limits file names to the opened folder. Hooks only receive Notice.
func Editor(cwd, kind string, nested []string) EditorReport {
	report := EditorReport{Decorations: []Decoration{}}
	report.Notice = inspectEvent(cwd, kind, nested, &report)
	return report
}

func (e *EditorReport) add(scope string, r Result) {
	if r.Error != "" {
		return
	}
	var strategy string
	switch r.Status {
	case "linked", "broken":
		strategy = "link"
	case "paused":
		strategy = "paused"
	case "clean", "modified", "outdated", "conflict":
		strategy = "copy"
	default:
		return
	}
	name, err := filepath.Rel(scope, r.Path)
	if err != nil || name == "." || !filepath.IsLocal(name) {
		return
	}
	e.Decorations = append(e.Decorations, Decoration{Available: r.Actions(), Path: filepath.ToSlash(name), Store: r.Store, Strategy: strategy, Status: r.Status, Live: r.liveStrategy})
}

func inspectEvent(cwd, kind string, args []string, editor *EditorReport) Notice {
	n := Notice{SchemaVersion: 2}
	p, err := Discover(cwd, false)
	if err != nil {
		if !errors.Is(err, errOutsideProject) || kind == "create" {
			n.Unavailable++
		}
		return n
	}
	if kind == "create" {
		provider, identity := "arc", p.MountID
		if identity == "" {
			provider, identity = "git", filepath.Dir(filepath.Dir(p.State))
		}
		if len(args) != 2 || args[0] != provider || args[1] != identity || p.Scope != "" {
			n.Unavailable++
			return n
		}
	}
	failed := map[string]bool{}
	id, err := identifier(p.State, "id", false)
	if err != nil {
		n.Unavailable++
		return n
	}
	if id == "" && kind != "create" {
		return n
	}
	if kind != "notify" {
		cfg, err := Effective(p)
		if err != nil {
			n.Unavailable++
		} else if cfg.Mode == "auto" && (kind == "enter" && id != "" || kind == "create" && id == "" && p.Scope == "") {
			updates, reports, e := Execute(cwd, Request{Verb: "pull", arrival: &arrival{p, id}})
			for _, r := range updates {
				if r.Error != "" {
					failed[r.Path] = true
				}
			}
			if e != nil || len(reports) > 0 {
				n.Unavailable++
			}
		}
	}
	rows, err := Run(cwd, Request{Verb: "status"})
	if err != nil {
		n.Unavailable++
		return n
	}
	// A nested workspace folder supplies its own counts, even for private
	// paths that never appear in the decorations list.
rowsLoop:
	for _, r := range rows {
		failure := failed[r.Path]
		delete(failed, r.Path)
		if editor != nil {
			for _, folder := range args {
				if strings.HasPrefix(r.Path, filepath.Join(p.Scope, folder)+"/") {
					continue rowsLoop
				}
			}
			editor.add(p.Scope, r)
		}
		switch r.Status {
		case "modified":
			n.Modified++
		case "conflict", "private":
			n.Conflicts++
		case "clean", "linked", "paused":
			if r.Error != "" || failure {
				n.Unavailable++
			}
		default:
			n.Unavailable++
		}
	}
	n.Unavailable += len(failed)
	return n
}
