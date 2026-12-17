package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/bmatcuk/doublestar/v4"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

var storeName = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*$")

func (s session) replaceState(key string, prev, next Snapshot) error {
	if s.MountID == "" {
		return Replace(s.State, key, prev, next)
	}
	rel, err := filepath.Rel(s.Root, s.State)
	if err != nil || !filepath.IsLocal(rel) {
		return errors.New("invalid mount state")
	}
	return ReplaceChecked(s.Root, filepath.Join(rel, key), prev, next, s.Revalidate)
}
func (s session) saveID() (string, error) {
	id, err := UUID()
	if err != nil {
		return "", err
	}
	return id, s.replaceState("id", Snapshot{}, NewSnapshot([]byte(id), 0600))
}
func (s *session) paths(managed []string, keys []string) ([]string, error) {
	if s.Verb == "init" {
		if len(keys) > 0 || s.Force {
			return nil, errors.New("run init in the desired subtree without paths or --force")
		}
		more, e := s.discoverFiles(managed, nil)
		return append(managed, more...), e
	}
	if len(keys) == 0 {
		return managed, nil
	}
	var selected []string
	for _, key := range keys {
		arg := strings.TrimPrefix(key, s.Scope+"/")
		match := func(k string) bool { return doublestar.MatchUnvalidated(arg, strings.TrimPrefix(k, s.Scope+"/")) }
		if s.Literal || !strings.ContainsAny(arg, "*?[") {
			selected = append(selected, key)
			continue
		}
		if !doublestar.ValidatePattern(arg) {
			return nil, fmt.Errorf("invalid glob %q", arg)
		}
		var matches []string
		if s.Verb == "add" {
			var err error
			matches, err = s.discoverFiles(nil, match)
			if err != nil {
				return nil, err
			}
		} else {
			for _, k := range managed {
				if match(k) {
					matches = append(matches, k)
				}
			}
		}
		if len(matches) == 0 {
			s.skips = append(s.skips, Result{Path: key, Status: "missing", Action: "skip", Error: "no matching paths"})
			continue
		}
		selected = append(selected, matches...)
	}
	slices.Sort(selected)
	return slices.Compact(selected), nil
}

func (s *session) discoverFiles(managed []string, match func(string) bool) ([]string, error) {
	var out []string
	rules := map[string][]rule{}
	if match == nil {
		spec, e := Read(s.Root, ".worktreeinclude")
		if e != nil {
			return nil, e
		}
		if spec.Mode.IsDir() {
			return nil, errors.New("expected a regular .worktreeinclude")
		}
		patterns, e := parse(".env\n.env.local\n.env.*.local\n"+strings.TrimPrefix(string(spec.Data), "\ufeff"), IgnoreOptions{MatchBytes: true})
		if e != nil {
			return nil, e
		}
		rules[""] = patterns
	}
	start := filepath.Join(s.Root, s.Scope)
	walk := filepath.WalkDir
	if s.MountID != "" {
		walk = s.walkArc
	}
	err := walk(start, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			rel, _ := filepath.Rel(s.Root, path)
			s.skips = append(s.skips, Result{Path: rel, Status: "blocked", Action: "skip", Error: err.Error()})
			return nil
		}
		if path == start {
			return nil
		}
		key, err := filepath.Rel(s.Root, path)
		if err != nil {
			return err
		}
		if validGitKey(key) != nil || strings.HasPrefix(d.Name(), ".stowaway-") || d.Name() == ".arc" || key == ".cache/stowaway" || slices.Contains(managed, key) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if _, e := os.Lstat(filepath.Join(path, ".git")); !os.IsNotExist(e) {
				return fs.SkipDir
			}
		}
		if match == nil {
			opts := IgnoreOptions{MatchBytes: true}
			for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
				for i := len(rules[""]) - 1; i >= 0; i-- {
					rule := rules[""][i]
					candidate := parent
					if rule.basename {
						candidate = filepath.Base(parent)
					}
					if rule.pattern.matches(opts.text(candidate)) {
						if rule.negate {
							return nil
						}
						break
					}
				}
			}
			if !ignored(rules, "", key, d.IsDir(), opts) {
				return nil
			}
		} else if !match(key) {
			return nil
		}
		out = append(out, key)
		if d.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	return out, err
}

func overlaps(keys []string, key string) bool {
	for _, other := range keys {
		if strings.HasPrefix(other, key+"/") || strings.HasPrefix(key, other+"/") {
			return true
		}
	}
	return false
}

func (s *session) execute(home string, keys []string) ([]Result, error) {
	project := filepath.Join(home, s.ID)
	defaultName := "default"
	current, err := Read(project, ".default")
	if err != nil {
		return nil, err
	}
	if current.Hash != "" {
		defaultName = string(current.Data)
	}
	if !storeName.MatchString(defaultName) || s.Store != "" && !storeName.MatchString(s.Store) {
		return nil, errors.New("invalid store name")
	}
	if s.Verb == "store" {
		if len(keys) != 1 || !storeName.MatchString(s.Paths[0]) {
			return nil, errors.New("expected store NAME")
		}
		name := s.Paths[0]
		if s.write {
			if e := Replace(project, ".default", current, NewSnapshot([]byte(name), 0600)); e != nil {
				return nil, e
			}
		}
		return []Result{{Path: name, Action: "default"}}, nil
	}
	if s.Store != "" {
		defaultName = s.Store
	}
	entries, err := os.ReadDir(project)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	stores := map[string]string{}
	byID := map[string]string{}
	paths := map[string]bool{}
	for _, d := range entries {
		if !d.IsDir() || !storeName.MatchString(d.Name()) {
			continue
		}
		s.data = filepath.Join(project, d.Name())
		id, e := identifier(s.data, "id", false)
		if e != nil {
			return nil, e
		}
		if id == "" {
			continue
		}
		if byID[id] != "" {
			return nil, errors.New("duplicate store ID")
		}
		byID[id] = d.Name()
		stores[d.Name()] = id
		inv, e := s.inventory()
		if e != nil {
			return nil, e
		}
		for _, k := range inv {
			if d.Name() == defaultName {
				paths[k] = true
			} else if !paths[k] {
				paths[k] = false
			}
		}
	}
	var managed []string
	owner := map[string]string{}
	for k, inDefault := range paths {
		name := defaultName
		state, e := Read(s.State, filepath.Join("files", k, ".stowaway/state.json"))
		if e != nil {
			return nil, e
		}
		var b binding
		if s.Store == "" && state.Hash != "" && json.Unmarshal(state.Data, &b) == nil && b.Project == s.ID && byID[b.Store] != "" && b.WT != "" && b.WT == s.wt {
			generation, e := identifier(filepath.Join(project, byID[b.Store]), filepath.Join("files", k, ".stowaway/generation"), false)
			if e != nil {
				return nil, e
			}
			if generation == "" || generation != b.Generation {
				managed = append(managed, k)
				continue
			}
			name = byID[b.Store]
			owner[k] = name
		}
		if name != defaultName || inDefault {
			managed = append(managed, k)
		}
	}
	local := *s
	local.data = s.State
	bound, err := local.inventory()
	if err != nil {
		return nil, err
	}
	if s.Verb == "doctor" || s.Verb == "status" {
		for _, k := range bound {
			if !slices.Contains(managed, k) {
				managed = append(managed, k)
			}
		}
	}
	slices.Sort(managed)
	keys, err = s.paths(managed, keys)
	if err != nil {
		return nil, err
	}
	out := s.skips
	verb := s.Verb
	for _, key := range keys {
		name := owner[key]
		if name == "" {
			name = defaultName
		}
		s.data = filepath.Join(project, name)
		s.store = stores[name]
		r := Result{Path: key, Store: name, Action: "skip"}
		s.Verb = verb
		if verb == "init" {
			s.Verb = "pull"
			if !slices.Contains(managed, key) {
				s.Verb = "add"
				if _, exists := paths[key]; exists {
					r.Status = "private"
					out = append(out, r)
					continue
				}
			}
		}
		e := func() error {
			for parent := filepath.Dir(key); parent != "."; parent = filepath.Dir(parent) {
				for _, root := range []string{s.data, s.State} {
					marker := filepath.Join(root, "files", parent, ".stowaway")
					if root == s.State {
						marker = filepath.Join(marker, "state.json")
					}
					if _, e := os.Lstat(marker); e == nil {
						return fmt.Errorf("managed ancestor %q", parent)
					} else if !os.IsNotExist(e) {
						return e
					}
				}
			}
			if overlaps(bound, key) || overlaps(managed, key) || overlaps(keys, key) {
				return errors.New("directory and descendant cannot be managed together")
			}
			if s.Verb == "add" && s.store == "" && s.write {
				var err error
				s.store, err = identifier(s.data, "id", true)
				if err != nil {
					return err
				}
				stores[name] = s.store
			}
			return s.process(&r)
		}()
		if e != nil {
			r.Error = e.Error()
			if r.Status == "" {
				r.Status = "blocked"
			}
		}
		out = append(out, r)
	}
	return out, nil
}
