package core

import (
	"errors"
	"path/filepath"
)

// Notice is the complete data exposed to integrations. Never include a path,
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
		if len(evidence) != 2 || evidence[0] != provider || evidence[1] != identity || p.Scope != "" {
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
	for _, r := range rows {
		failure := failed[r.Path]
		delete(failed, r.Path)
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
