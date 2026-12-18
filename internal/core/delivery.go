package core

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

type Delivery struct {
	Root string `json:"root"`
	Mode string `json:"mode,omitempty"`
	Result
}
type event struct {
	source                  Result
	receiver, project, mode string
}

func (s session) authorize() error {
	if e := s.checkArrival(); e != nil {
		return e
	}
	ev := s.incoming
	if ev == nil {
		return nil
	}
	if s.Project.ID != ev.project || s.wt == "" || s.wt != ev.receiver || s.store == "" || s.store != ev.source.storeID {
		return errors.New("unverified destination")
	}
	id, err := identifier(s.State, "id", false)
	if err != nil || id != ev.receiver {
		return errors.New("destination identity changed")
	}
	if err := s.verifyAddress(); err != nil {
		return err
	}
	cfg, err := Effective(s.Project)
	if err != nil || cfg.Mode != ev.mode || cfg.Mode == "manual" {
		return errors.New("receiver policy changed")
	}
	return nil
}
func (s session) validateDelivery(gen, version string) error {
	if ev := s.incoming; ev != nil {
		if err := s.authorize(); err != nil {
			return err
		}
		if gen != ev.source.Generation || version != ev.source.Version {
			return errors.New("stale publication")
		}
	}
	return nil
}

func (s session) checkDestination(meta, gen, live string, raw Snapshot) error {
	if s.incoming == nil && s.arrival == nil {
		return nil
	}
	if err := s.authorize(); err != nil {
		return err
	}
	store, e := identifier(s.data, "id", false)
	if e != nil || store != s.store {
		return errors.New("destination store changed")
	}
	current, e := identifier(s.data, filepath.Join(meta, "generation"), false)
	if e != nil || current != gen {
		return errors.New("destination generation changed")
	}
	strategy, e := active(s.data, meta)
	if e != nil || strategy != live || s.incoming != nil && (live != "") != (s.incoming.source.Action == "on") {
		return errors.New("stale strategy")
	}
	state, e := Read(s.State, filepath.Join(meta, "state.json"))
	if e != nil || state.Hash != raw.Hash {
		return errors.New("destination binding changed")
	}
	return nil
}

func deliver(src Project, id string, results []Result) []Delivery {
	var out []Delivery
	candidates, err := Known(src.ID)
	if err != nil {
		return []Delivery{{Result: Result{Action: "skip", Error: err.Error()}}}
	}
	for _, dest := range candidates {
		if dest.ID == id {
			continue
		}
		for _, r := range results {
			if r.Error != "" || !r.Verified && !r.StrategyChanged {
				continue
			}
			d := Delivery{Root: dest.Root, Result: Result{Path: r.Path, Store: r.Store, Action: "skip"}}
			e := func() error {
				if dest.Problem != "" {
					return errors.New(dest.Problem)
				}
				if root, e := os.Lstat(dest.Root); e != nil || !root.IsDir() {
					return errors.New("unavailable working copy")
				}
				p, e := Discover(dest.Root, false)
				if e != nil {
					return e
				}
				if p.Root != dest.Root || p.ID != src.ID || p.Scope != "" {
					return errors.New("unverified worktree")
				}
				actual, e := identifier(p.State, "id", false)
				if e != nil || actual != dest.ID {
					return errors.New("unverified worktree identity")
				}
				mode, e := Effective(p)
				if e != nil {
					return e
				}
				d.Mode = mode.Mode
				if d.Mode == "manual" || d.Mode == "safe" && !r.Published && !r.StrategyChanged {
					return nil
				}
				q := Request{Verb: "pull", Paths: []string{r.Path}, Literal: true, UpdateOnly: d.Mode == "safe", incoming: &event{r, dest.ID, p.ID, d.Mode}}
				got, e := Run(p.Root, q)
				if e != nil {
					return e
				}
				if len(got) != 1 {
					return fmt.Errorf("unexpected result for %q", r.Path)
				}
				d.Result = got[0]
				return nil
			}()
			if e != nil {
				d.Error = e.Error()
			}
			d.DisplayPath = r.DisplayPath
			out = append(out, d)
		}
	}
	return out
}

type publication struct {
	project Project
	wt      string
}

func Execute(cwd string, q Request) ([]Result, []Delivery, error) {
	var pub publication
	q.sender = &pub
	results, e := Run(cwd, q)
	defer func() {
		for i := range results {
			results[i].before = Snapshot{}
		}
	}()
	deliveries := []Delivery{}
	if e != nil || q.DryRun || pub.wt == "" {
		return results, deliveries, e
	}
	// Core has released the writer lock. Cache failures are delivery failures only.
	if err := Register(pub.project, pub.wt); err != nil {
		deliveries = append(deliveries, Delivery{Root: pub.project.Root, Result: Result{Action: "registration", Error: err.Error()}})
	}
	if q.Verb == "push" || q.Verb == "link" {
		deliveries = append(deliveries, deliver(pub.project, pub.wt, results)...)
	}
	return results, deliveries, nil
}

func Settings(cwd string, q Request) (Setting, error) {
	var p Project
	var err error
	if !q.Global {
		p, err = Discover(cwd, false)
		if err != nil {
			return Setting{}, err
		}
	}
	args := q.Paths
	if len(args) > 2 || len(args) > 0 && args[0] != "sync" || q.Unset && len(args) != 1 || q.Unset && q.Global {
		return Setting{}, errors.New("expected config [--global] sync MODE or config --unset sync")
	}
	if len(args) < 2 && !q.Unset {
		return Effective(p)
	}
	if q.DryRun {
		return Setting{}, errors.New("config writes do not support --dry-run")
	}
	mode := ""
	if len(args) == 2 {
		mode = args[1]
	}
	home, err := xdgPath("XDG_CONFIG_HOME", ".config", "stowaway-v2")
	if err != nil {
		return Setting{}, err
	}
	unlock, err := Lock(home)
	if err != nil {
		return Setting{}, err
	}
	defer unlock()
	return Configure(p, mode, q.Global, q.Unset)
}
func Availability(cwd string) string {
	p, e := Discover(cwd, false)
	if e != nil {
		return "availability unknown"
	}
	list, e := Known(p.ID)
	if e != nil {
		return "availability unknown"
	}
	up, total := 0, 0
	for _, c := range list {
		if c.Root == p.Root {
			continue
		}
		total++
		if c.Problem != "" {
			continue
		}
		other, e := Discover(c.Root, false)
		if e == nil && other.ID == p.ID && other.Root == c.Root {
			if id, e := identifier(other.State, "id", false); e == nil && id == c.ID {
				up++
			}
		}
	}
	return fmt.Sprintf("%d of %d known peers available", up, total)
}
