package core

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type Request struct {
	ExplicitFile, Stat, RelativeDiff         bool
	Editor                                   bool
	Expect                                   string
	arrival                                  *arrival
	Global, Unset                            bool
	Sync                                     string
	incoming                                 *event
	sender                                   *publication
	UseShared, Fix, Yes                      bool
	Store                                    string
	Literal                                  bool
	Verb                                     string
	Paths                                    []string
	DryRun, Force, UseLocal, All, UpdateOnly bool
}

type Result struct {
	liveStrategy bool
	Target       string `json:"target,omitempty"`
	Expected     string `json:"expected,omitempty"`
	LinkContent  string `json:"content,omitempty"`
	External     bool   `json:"external,omitempty"`
	DisplayPath  string `json:"-"`
	ContentState string `json:"-"`
	LocalExists  bool   `json:"-"`
	*EditorResult
	before          Snapshot
	storeID         string
	StrategyChanged bool   `json:"strategyChanged,omitempty"`
	Generation      string `json:"generation,omitempty"`
	Version         string `json:"version,omitempty"`
	Store           string `json:"store"`
	Path            string `json:"path"`
	Status          string `json:"status"`
	Action          string `json:"action"`
	Error           string `json:"error,omitempty"`
	Diff            string `json:"diff,omitempty"`
	Verified        bool   `json:"verified,omitempty"`
	Published       bool   `json:"published,omitempty"`
}

type binding struct {
	Project, Store, Generation, WT, Base string
}

type session struct {
	initialID string
	skips     []Result
	Project
	Request
	data, store, wt string
	write           bool
}

func dataHome() (string, error) {
	dir := os.Getenv("XDG_DATA_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local/share")
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("absolute data directory required")
	}
	return filepath.Join(dir, "stowaway-v2"), nil
}

func identifier(root, key string, write bool) (string, error) {
	old, err := Read(root, key)
	if err != nil {
		return "", err
	}
	if old.Hash != "" {
		v := string(old.Data)
		if !validID(v) {
			return "", fmt.Errorf("invalid identity in %s", key)
		}
		return v, nil
	}
	if !write {
		return "", nil
	}
	id, err := UUID()
	if err != nil {
		return "", err
	}
	return id, Replace(root, key, old, NewSnapshot([]byte(id), 0600))
}
func validID(s string) bool {
	b, err := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	return err == nil && len(b) == 16 && len(s) <= 36
}

func Run(cwd string, q Request) ([]Result, error) {
	if q.Sync != "" && q.Verb != "init" || q.Global || q.Unset {
		return nil, errors.New("invalid config option")
	}
	link := q.Verb == "link"
	if link {
		if len(q.Paths) == 0 {
			return nil, errors.New("expected link on|off|pause|resume")
		}
		q.Verb = q.Paths[0]
		q.Paths = q.Paths[1:]
	}
	switch q.Verb {
	case "on", "off", "pause", "resume":
		if !link {
			return nil, errors.New("use link subcommand")
		}
	case "forget", "doctor":
	case "store", "init", "status", "diff", "pull", "push", "add", "restore":
	default:
		return nil, fmt.Errorf("unknown command %q", q.Verb)
	}
	if link && q.Verb != "on" && q.Verb != "off" && q.Verb != "pause" && q.Verb != "resume" {
		return nil, errors.New("invalid link command")
	}
	if q.Editor && (q.Verb != "status" && q.Verb != "diff" || q.Verb == "diff" && (!q.Literal || len(q.Paths) != 1)) {
		return nil, errors.New("use status --editor or diff --editor --literal -- PATH")
	}
	if q.Expect != "" {
		if !q.Literal || len(q.Paths) != 1 || q.All {
			return nil, errors.New("--expect requires exactly one --literal path")
		}
		switch q.Verb {
		case "add", "pull", "push", "restore", "forget", "on", "off", "pause", "resume":
		case "doctor":
			if !q.Fix {
				return nil, errors.New("--expect requires doctor --fix")
			}
		default:
			return nil, errors.New("--expect requires a file operation")
		}
	}
	mass := q.Verb == "restore" || q.Verb == "forget" || q.Verb == "on" || q.Verb == "off"
	if q.Verb == "off" && !q.Yes && !q.DryRun {
		return nil, errors.New("link off can break links in other worktrees, including unknown or unavailable ones. Confirm with --yes")
	}
	if q.Fix && q.Verb != "doctor" || q.UseShared && (q.Verb != "resume" && q.Verb != "off" || q.UseLocal) || q.All && (!mass || len(q.Paths) > 0) || q.UseLocal && q.Verb != "push" && q.Verb != "resume" || q.UpdateOnly && q.Verb != "pull" {
		return nil, errors.New("invalid option for command")
	}
	if len(q.Paths) == 0 && (q.Verb == "add" || mass && !q.All || q.Verb == "pause" || q.Verb == "resume") {
		return nil, errors.New("explicit paths required")
	}
	p, err := Discover(cwd, false)
	if err != nil {
		return nil, err
	}
	keys := []string{}
	for _, arg := range q.Paths {
		k, e := p.Key(strings.TrimSuffix(arg, "/"))
		if e != nil {
			return nil, e
		}
		keys = append(keys, k)
	}
	home, err := dataHome()
	if err != nil {
		return nil, err
	}
	for _, pair := range [][2]string{{p.Root, home}, {home, p.Root}} {
		rel, e := filepath.Rel(strings.ToLower(pair[0]), strings.ToLower(pair[1]))
		if e != nil || filepath.IsLocal(rel) {
			return nil, errors.New("data directory overlaps worktree")
		}
	}
	initialID := p.ID
	write := (q.Verb != "doctor" || q.Fix) && !q.DryRun && q.Verb != "status" && q.Verb != "diff"
	if write && q.Verb == "add" && len(keys) > 0 && (q.Literal || !strings.ContainsAny(strings.Join(keys, ""), "*?[")) {
		// Invalid explicit paths must not initialize a new worktree.
		blocked := []Result{}
		for _, k := range keys {
			if e := p.Check(k, q.Force); e != nil {
				blocked = append(blocked, Result{Path: k, Status: "blocked", Action: "skip", Error: e.Error()})
			}
		}
		if len(blocked) == len(keys) {
			for i := range blocked {
				blocked[i].DisplayPath = strings.TrimPrefix(blocked[i].Path, p.Scope+"/")
			}
			return blocked, nil
		}
	}
	if write {
		unlock, e := Lock(home)
		if e != nil {
			return nil, e
		}
		defer unlock()
		current, e := Discover(cwd, q.Verb == "add" || q.Verb == "init" || q.Verb == "store")
		if e != nil {
			return nil, e
		}
		if current.MountID != p.MountID || current.Root != p.Root || current.State != p.State || current.Scope != p.Scope || current.ID != p.ID && !strings.HasPrefix(p.ID, "git-uninitialized-") {
			return nil, errors.New("working copy changed")
		}
		p = current
	}
	s := session{Project: p, Request: q, write: write, initialID: initialID}
	if s.wt, err = identifier(p.State, "id", false); err != nil {
		return nil, err
	}
	if s.arrival != nil {
		if err := s.checkArrival(); err != nil {
			return nil, err
		}
		if s.wt == "" {
			s.wt, err = s.saveID()
			if err != nil {
				return nil, err
			}
			s.arrival.id = s.wt
		}
	}
	if q.Verb == "init" {
		if len(keys) > 0 || q.Force {
			return nil, errors.New("init takes no paths or force")
		}
		if q.Sync != "" && q.Sync != "manual" && q.Sync != "safe" && q.Sync != "auto" {
			return nil, errors.New("invalid sync mode")
		}
		if write {
			if q.Sync != "" {
				if _, e := Configure(p, q.Sync, false, false); e != nil {
					return nil, e
				}
			}
			if s.wt == "" {
				s.wt, err = s.saveID()
				if err != nil {
					return nil, err
				}
			}
		}
	}
	results, e := s.execute(home, keys)
	for i := range results {
		results[i].DisplayPath = strings.TrimPrefix(results[i].Path, p.Scope+"/")
	}
	if q.Editor {
		for i := range results {
			r := &results[i]
			if r.EditorResult == nil {
				r.EditorResult = &EditorResult{}
			}
			r.Relative = strings.TrimPrefix(r.Path, p.Scope+"/")
		}
	}
	if e == nil && write && q.sender != nil && q.Verb != "doctor" && q.Verb != "store" && q.Verb != "forget" {
		ok := (q.Verb == "init" || s.arrival != nil) && len(results) == 0
		for _, r := range results {
			if r.Error == "" && r.Action != "skip" {
				ok = true
			}
		}
		if ok {
			*q.sender = publication{p, s.wt}
		}
	}
	return results, e
}

func (s session) inventory() ([]string, error) {
	var keys []string
	root, err := os.OpenRoot(s.data)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	start := filepath.Join("files", s.Scope)
	err = fs.WalkDir(root.FS(), start, func(name string, d fs.DirEntry, e error) error {
		if e != nil {
			if name == start && errors.Is(e, fs.ErrNotExist) {
				return nil
			}
			return e
		}
		if !d.IsDir() {
			return fmt.Errorf("invalid inventory entry %q", name)
		}
		if d.Name() == ".stowaway" {
			if s.data == s.State {
				if _, e := root.Stat(filepath.Join(name, "state.json")); os.IsNotExist(e) {
					return fs.SkipDir
				} else if e != nil {
					return e
				}
			}
			key := strings.TrimPrefix(filepath.Dir(name), "files/")
			keys = append(keys, key)
			return fs.SkipDir
		}
		return nil
	})
	return keys, err
}

func classify(base, local, shared string) string {
	switch {
	case shared == "":
		return "unmanaged"
	case local == "":
		return "missing"
	case base == "":
		return "private"
	case local == shared:
		return "clean"
	case base == shared:
		return "modified"
	case base == local:
		return "outdated"
	default:
		return "conflict"
	}
}

func (s *session) process(r *Result) (resultErr error) {
	key := r.Path
	r.storeID = s.store
	if err := s.authorize(); err != nil {
		return err
	}
	if err := validGitKey(key); err != nil {
		return err
	}
	meta := filepath.Join("files", key, ".stowaway")
	stateKey := filepath.Join(meta, "state.json")
	generationKey := filepath.Join(meta, "generation")
	gen, err := identifier(s.data, generationKey, false)
	if err != nil {
		return err
	}
	raw, err := Read(s.State, stateKey)
	if err != nil {
		return err
	}
	var b binding
	if raw.Hash != "" {
		if json.Unmarshal(raw.Data, &b) != nil || b.Project != s.ID || b.Store != s.store || s.store == "" || b.Generation != gen || gen == "" || b.Base == "" {
			r.Status = "forgotten"
			return errors.New("unknown or stale binding; retained private version, inspect before reconnecting")
		}
		if b.WT != s.wt || s.wt == "" {
			b = binding{}
		}
	}
	live, e := active(s.data, meta)
	if e != nil {
		return e
	}
	r.liveStrategy = live != ""
	info, _ := os.Lstat(filepath.Join(s.Root, key))
	if live != "" || strings.HasPrefix(b.Base, "paused:") || info != nil && info.Mode()&os.ModeSymlink != 0 || s.Verb == "doctor" || s.Verb == "forget" || s.Verb == "on" || s.Verb == "off" || s.Verb == "pause" || s.Verb == "resume" {
		return s.linkOperation(r, meta, gen, live, b, raw)
	}
	file := filepath.Join(meta, "copy")
	check := s.Check
	if info, e := os.Lstat(filepath.Join(s.data, file)); e == nil && info.IsDir() {
		check = s.CheckDir
	}
	if e := check(key, s.Force); e != nil {
		return e
	}
	local, err := Read(s.Root, key)
	if err != nil {
		return err
	}

	var shared Snapshot

	shared, err = Read(s.data, file)
	if err != nil {
		return err
	}
	if (gen == "") != (shared.Hash == "") && !(s.Verb == "add" && gen != "" && (raw.Hash == "" || b.Base == "pending-add") && shared.Hash == "") {
		return errors.New("interrupted registration: preserve both versions")
	}
	if gen != "" && s.store == "" {
		return errors.New("missing store identity")
	}
	if e := s.checkDestination(meta, gen, "", raw); e != nil {
		return e
	}
	if e := s.validateDelivery(gen, shared.Hash); e != nil {
		return e
	}
	r.Status = classify(b.Base, local.Hash, shared.Hash)
	r.LocalExists = local.Hash != ""
	if err := s.review(r, gen, "", raw, local, shared); err != nil {
		return err
	}
	receive := shared
	if !s.Editor && s.DryRun && (shared.Tree != nil || local.Tree != nil) {
		if s.Verb == "push" || s.Verb == "add" {
			r.Diff = TreeDiff(shared, local)
		} else {
			r.Diff = TreeDiff(local, shared)
		}
	}
	if s.Verb == "status" {
		return nil
	}
	if s.Verb == "diff" {
		if !s.Editor && shared.Hash == "" {
			return errors.New("not managed; no shared version to compare")
		}
		if !s.Editor && local.Hash != shared.Hash {
			return s.comparison(r, shared, local)
		}
		return nil
	}
	switch s.Verb {
	case "add":
		if shared.Hash != "" || local.Hash == "" {
			return errors.New("expected a new, existing local file")
		}
		r.Action = "add"
	case "restore", "pull":
		if gen == "" {
			return errors.New("unmanaged path")
		}
		if s.Verb == "pull" {
			if r.Status == "conflict" && s.incoming != nil && s.incoming.mode == "auto" {
				base := s.incoming.source.before
				if base.Hash == "" || base.Hash != b.Base {
					return errors.New("conflict: common base unavailable")
				}
				receive, err = Merge(local, base, shared)
				if err != nil {
					return fmt.Errorf("conflict: %w", err)
				}
				r.Action = "merged"
				break
			}
			if r.Status == "private" || r.Status == "conflict" {
				return errors.New("local data retained; choose a version explicitly")
			}
			if r.Status == "modified" || s.UpdateOnly && r.Status == "missing" {
				return nil
			}
		}
		r.Action = "receive"
	case "push":
		if gen == "" || local.Hash == "" || b.Base == "" {
			return errors.New("no bound local file")
		}
		if (r.Status == "outdated" || r.Status == "conflict") && !s.UseLocal {
			return errors.New("incoming changes; inspect diff")
		}
		r.Action = "publish"
	}
	if r.Status == "clean" {
		r.Action = "verify"
	}
	if !s.write {
		return nil
	}
	if err = check(key, s.Force); err != nil {
		return err
	}
	for _, check := range []struct{ root, path, hash string }{{s.Root, key, local.Hash}, {s.data, file, shared.Hash}, {s.State, stateKey, raw.Hash}} {
		v, e := Read(check.root, check.path)
		if e != nil {
			return e
		}
		if v.Hash != check.hash {
			return errors.New("changed during operation")
		}
	}
	if e := s.authorize(); e != nil {
		return e
	}
	if s.wt == "" {
		s.wt, err = s.saveID()
		if err != nil {
			return err
		}
	}
	if r.Action == "add" {
		gen, err = identifier(s.data, generationKey, true)
		if err != nil {
			return err
		}
	}
	// A crash can leave an editor's old buffer looking identical to the last
	// base. Mark the transition before touching either side. An unfinished
	// transition only converges automatically when the two sides agree.
	applied := false
	// With no trusted base, a failed first receive must leave any later
	// local file private, even if its bytes match the shared version.
	if r.Action != "verify" && b.Base != "" {
		marker := binding{s.ID, s.store, gen, s.wt, "pending-" + r.Action}
		bytes, e := json.Marshal(marker)
		if e != nil {
			return e
		}
		pending := NewSnapshot(bytes, 0600)
		if e = s.replaceState(stateKey, raw, pending); e != nil {
			return e
		}
		previous := raw
		defer func() {
			if !applied && !errors.Is(resultErr, errAfterInstall) {
				if restoreErr := s.replaceState(stateKey, pending, previous); restoreErr != nil {
					resultErr = errors.Join(resultErr, fmt.Errorf("could not restore previous base: %w", restoreErr))
				}
			}
		}()
		raw = pending
	}
	for _, v := range []struct{ root, key, id string }{{s.data, "id", s.store}, {s.State, "id", s.wt}, {s.data, generationKey, gen}} {
		actual, e := identifier(v.root, v.key, false)
		if e != nil {
			return e
		}
		if actual != v.id {
			return errors.New("identity changed before write")
		}
	}
	if e := check(key, s.Force); e != nil {
		return e
	}
	recheck := func() error {
		if e := s.checkDestination(meta, gen, "", raw); e != nil {
			return e
		}
		if e := s.Revalidate(); e != nil {
			return e
		}
		if e := check(key, s.Force); e != nil {
			return e
		}
		root, path, want := s.Root, key, local.Hash
		if r.Action == "receive" || r.Action == "merged" {
			root, path, want = s.data, file, shared.Hash
		}
		latest, e := Read(root, path)
		if e != nil {
			return e
		}
		if latest.Hash != want {
			return errors.New("source changed during staging")
		}
		return nil
	}
	switch r.Action {
	case "add", "publish":
		if r.Action == "publish" && shared.Tree == nil {
			r.before = shared
		}
		if err = ReplaceChecked(s.data, file, shared, local, recheck); err != nil {
			return err
		}
		shared = local
	case "receive", "merged":
		if err = ReplaceChecked(s.Root, key, local, receive, recheck); err != nil {
			return err
		}
	}
	applied = true
	b = binding{s.ID, s.store, gen, s.wt, shared.Hash}
	content, err := json.Marshal(b)
	if err != nil {
		return err
	}
	next := NewSnapshot(content, 0600)
	if raw.Hash != next.Hash {
		if err = s.replaceState(stateKey, raw, next); err != nil {
			return fmt.Errorf("content applied, base not recorded: %w", err)
		}
	}
	r.Generation = gen
	r.Version = shared.Hash
	r.Verified = true
	r.Published = r.Action == "publish"
	return nil
}

func (s session) comparison(r *Result, shared, local Snapshot) error {
	name := r.Path
	if s.RelativeDiff {
		name = strings.TrimPrefix(name, s.Scope+"/")
	}
	return compare(r, shared, local, name, s.Stat)
}
func (r Result) IsLive() bool { return r.liveStrategy }
func (r Result) Issue() bool {
	return r.Error != "" || r.Status != "linked" && (r.Status != "clean" || r.IsLive())
}
