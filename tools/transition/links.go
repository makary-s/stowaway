package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"stowaway/internal/core"
	"stowaway/tools/transition/catalog"
	"strings"
)

func aliases(old, legacy string, o catalog.Object) (map[string]bool, error) {
	allowed := map[string]bool{o.Source: true}
	data, e := core.Read(old, ".stowaway/projects.json")
	if e != nil || data.Hash == "" {
		return allowed, e
	}
	var idx struct{ Aliases map[string]string }
	if e = json.Unmarshal(data.Data, &idx); e != nil {
		return nil, e
	}
	suffix := filepath.Join("shared", o.Key, ".stowaway", filepath.Base(o.Key))
	store := strings.TrimSuffix(o.Source, "/"+filepath.Join(legacy, suffix))
	for alias := range idx.Aliases {
		name := alias
		for n := 0; idx.Aliases[name] != ""; n++ {
			next := idx.Aliases[name]
			if n >= len(idx.Aliases) || filepath.Base(name) != name || !filepath.IsLocal(name) || name == "." || filepath.Base(next) != next || !filepath.IsLocal(next) || next == "." {
				return nil, errors.New("invalid project alias")
			}
			name = next
		}
		if name != legacy {
			continue
		}
		for name = alias; name != legacy; name = idx.Aliases[name] {
			got, e := os.Readlink(filepath.Join(store, name))
			if e != nil || got != idx.Aliases[name] {
				return nil, errors.New("unverified alias chain")
			}
		}
		allowed[filepath.Join(store, alias, suffix)] = true
	}
	return allowed, nil
}

func journalKey(root, key string) string {
	return fmt.Sprintf("links/%x", sha256.Sum256([]byte(root+"\x00"+key)))
}

func inspect(projects []core.Project, objects []catalog.Object, old, legacy, dir string, targets map[string]string, action string, keep map[string]string) ([]change, error) {
	var result []change
	byKey := map[string][]catalog.Object{}
	for _, o := range objects {
		byKey[o.Key] = append(byKey[o.Key], o)
	}
	for _, p := range projects {
		for key, options := range byKey {
			if _, e := p.Key(key); e != nil {
				return nil, e
			}
			path := filepath.Join(p.Root, key)
			info, e := os.Lstat(path)
			if e != nil && !os.IsNotExist(e) {
				return nil, e
			}
			if info == nil || info.Mode()&os.ModeSymlink == 0 {
				// Never collapse a private directory around a historical leaf link.
				if info != nil && info.IsDir() {
					for _, o := range options {
						for sub := range o.Redirects {
							if child, e := os.Lstat(filepath.Join(p.Root, sub)); e != nil && !os.IsNotExist(e) {
								return nil, e
							} else if e == nil && child.Mode()&os.ModeSymlink != 0 {
								return nil, fmt.Errorf("inspect redirected child %q inside private directory", sub)
							}
						}
					}
				}
				kind := "absent"
				if info != nil {
					kind = "private"
				}
				fmt.Printf("%q %q %s\n", p.Root, key, kind)
				continue
			}
			if e = p.CheckLink(key, false); e != nil {
				return nil, e
			}
			src, e := core.ReadEntry(p.Root, key)
			if e != nil {
				return nil, e
			}
			var match *change
			for _, o := range options {
				allowed, e := aliases(old, legacy, o)
				if e != nil {
					return nil, e
				}
				target := targets[o.Store+"/"+key]
				original := src.Link
				if target != "" && src.Link == target {
					data, e := core.Read(dir, journalKey(p.Root, key))
					if e != nil {
						return nil, e
					}
					original = string(data.Data)
				}
				if !allowed[original] {
					continue
				}
				if match != nil {
					return nil, fmt.Errorf("ambiguous link at %q", path)
				}
				match = &change{p, o, original, src.Link, target}
			}
			if expected, ok := keep[path]; ok {
				// An exception is for one inspected private link only. Never resolve its target.
				if match != nil || src.Link != expected {
					return nil, fmt.Errorf("link changed or belongs to Stowaway at %q", path)
				}
				for _, item := range [][2]string{{dir, journalKey(p.Root, key)}, {p.State, filepath.Join("files", key, ".stowaway/state.json")}} {
					v, e := core.Read(item[0], item[1])
					if e != nil || v.Hash != "" {
						return nil, fmt.Errorf("cannot exclude a recorded link at %q", path)
					}
				}
				delete(keep, path)
				fmt.Printf("%q %q private link retained\n", p.Root, key)
				continue
			}
			if match == nil {
				return nil, fmt.Errorf("unrecognized link at %q", path)
			}
			if action == "rollback" && match.current == match.old {
				continue
			}
			fmt.Printf("%q %q linked to store %q\n", p.Root, key, match.object.Store)
			result = append(result, *match)
		}
	}
	if len(keep) != 0 {
		return nil, errors.New("unmatched --keep-link, verify the path and worktree")
	}
	return result, nil
}

func (c change) switchLink(action, dir string) error {
	p, key := c.project, c.object.Key
	if e := c.identify(dir); e != nil {
		return e
	}
	name := journalKey(p.Root, key)
	orig := core.NewSnapshot([]byte(c.old), 0600)
	saved, e := core.Read(dir, name)
	if e != nil {
		return e
	}
	if saved.Hash == "" && action == "apply" && c.current == c.old {
		if e = core.Replace(dir, name, saved, orig); e != nil {
			return e
		}
	} else if saved.Hash != orig.Hash {
		return errors.New("unverified original link")
	}
	dest := c.target
	if action == "rollback" {
		dest = c.old
	}
	check := func() error {
		if err := p.Revalidate(); err != nil {
			return err
		}
		if err := c.validate(dir); err != nil {
			return err
		}
		if err := checkExposure(dir, c.target, c.object.Snapshot.Hash); err != nil {
			return err
		}
		if err := p.CheckLink(key, false); err != nil {
			return err
		}
		data, err := core.Read(filepath.Dir(c.object.Source), filepath.Base(c.object.Source))
		if err != nil || data.Hash != c.object.Snapshot.Hash {
			return errors.New("legacy data changed")
		}
		live, err := core.Read(filepath.Dir(c.target), "data")
		if err != nil || live.Hash == "" {
			return errors.New("missing live version")
		}
		return nil
	}
	if e = check(); e != nil {
		return e
	}
	if c.current != dest {
		if e = core.ReplaceChecked(p.Root, key, core.LinkSnapshot(c.current), core.LinkSnapshot(dest), check); e != nil {
			return e
		}
	}
	actual, e := core.ReadEntry(p.Root, key)
	if e != nil || actual.Link != dest {
		return errors.New("link changed during transition")
	}
	if action == "rollback" {
		return nil
	}
	if e = save(dir, exposureKey(c.target), c.target, true); e != nil {
		return e
	}
	return c.bind()
}

// Create only missing metadata. An existing pause or a different generation
// belongs to a later operation and must never be replaced by the transition.
func (c change) bind() error {
	p, key := c.project, c.object.Key
	root, base := stateRoot(p)
	check := func() error {
		if err := p.Revalidate(); err != nil {
			return err
		}
		v, err := core.ReadEntry(p.Root, key)
		if err != nil || v.Link != c.target {
			return errors.New("link changed before recording binding")
		}
		return nil
	}
	id, e := core.Read(p.State, "id")
	if e != nil {
		return e
	}
	if id.Hash == "" {
		return errors.New("lost worktree identity")
	}
	meta := filepath.Dir(filepath.Dir(c.target))
	store := strings.TrimSuffix(meta, "/"+filepath.Join("files", key, ".stowaway"))
	sid, e := core.Read(store, "id")
	if e != nil {
		return e
	}
	gen, e := core.Read(meta, "generation")
	if e != nil {
		return e
	}
	live, e := core.Read(filepath.Dir(c.target), "data")
	if e != nil || live.Hash == "" {
		return errors.New("live object disappeared")
	}

	b := binding{p.ID, string(sid.Data), string(gen.Data), string(id.Data), live.Hash}
	state := filepath.Join("files", key, ".stowaway/state.json")
	raw, e := core.Read(p.State, state)
	if e != nil {
		return e
	}
	if raw.Hash != "" {
		var existing binding
		if json.Unmarshal(raw.Data, &existing) != nil || strings.HasPrefix(existing.Base, "paused:") {
			return errors.New("unexpected binding")
		}
		existing.Base = b.Base
		if existing != b {
			return errors.New("binding changed")
		}
		return nil
	}
	data, e := json.Marshal(b)
	if e != nil {
		return e
	}
	return core.ReplaceChecked(root, filepath.Join(base, state), raw, core.NewSnapshot(data, 0600), check)
}
