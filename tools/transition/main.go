// Command transition is an offline, one-time utility. Never link it into stowaway.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"stowaway/internal/core"
	"stowaway/tools/transition/catalog"
	"strings"
)

type change struct {
	project              core.Project
	object               catalog.Object
	old, current, target string
}
type record struct {
	Project, Legacy string
	Targets         map[string]string
	Identities      map[string]string
}

func save(root, key string, v any, create bool) error {
	data, e := json.Marshal(v)
	if e != nil {
		return e
	}
	actual, e := core.Read(root, key)
	if e != nil {
		return e
	}
	next := core.NewSnapshot(data, 0600)
	if actual.Hash == "" && create {
		return core.Replace(root, key, actual, next)
	}
	if actual.Hash != next.Hash {
		return fmt.Errorf("missing or changed transition record %q", key)
	}
	return nil
}

func disjoint(a, b string) bool {
	for _, pair := range [][2]string{{a, b}, {b, a}} {
		rel, e := filepath.Rel(strings.ToLower(pair[0]), strings.ToLower(pair[1]))
		if e != nil || filepath.IsLocal(rel) {
			return false
		}
	}
	return true
}

func run(args []string) error {
	if len(args) < 4 {
		return errors.New("usage: transition scan|prepare|apply|rollback LEGACY BACKUP [--keep-link PATH TARGET] WT...")
	}
	action, legacy, dir := args[0], args[1], args[2]
	switch action {
	case "scan", "prepare", "apply", "rollback":
	default:
		return errors.New("unknown action")
	}
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		home, e := os.UserHomeDir()
		if e != nil {
			return e
		}
		data = filepath.Join(home, ".local/share")
	}
	old, fresh := filepath.Join(data, "stowaway"), filepath.Join(data, "stowaway-v2")
	if !filepath.IsAbs(data) || !filepath.IsAbs(dir) || dir != filepath.Clean(dir) || !disjoint(old, dir) || !disjoint(fresh, dir) {
		return errors.New("use separate absolute backup and storage paths")
	}
	for _, path := range []string{old, filepath.Dir(dir), filepath.Join(old, ".stowaway")} {
		if resolved, e := filepath.EvalSymlinks(path); e != nil || resolved != path {
			return fmt.Errorf("expected a physical directory at %q", path)
		}
	}
	var projects []core.Project
	var id string
	keep := map[string]string{}
	roots := args[3:]
	for len(roots) > 0 && roots[0] == "--keep-link" {
		if len(roots) < 4 {
			return errors.New("expected --keep-link PATH TARGET followed by a worktree")
		}
		path, target := roots[1], roots[2]
		if !filepath.IsAbs(path) || !filepath.IsAbs(target) || path != filepath.Clean(path) || target != filepath.Clean(target) || !disjoint(old, target) || !disjoint(fresh, target) || keep[path] != "" {
			return errors.New("expected a unique absolute link path and an external absolute target")
		}
		keep[path] = target
		roots = roots[3:]
	}
	for _, root := range roots {
		p, e := core.Discover(root, false)
		if e != nil || root != p.Root || p.Scope != "" || strings.HasPrefix(p.ID, "git-uninitialized-") || id != "" && id != p.ID || !disjoint(root, dir) || !disjoint(root, old) || !disjoint(root, fresh) {
			return fmt.Errorf("unavailable, overlapping or mismatched root %q", root)
		}
		id = p.ID
		projects = append(projects, p)
	}
	lock, e := os.OpenFile(filepath.Join(old, ".stowaway", "writer.lock"), os.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if e != nil {
		return e
	}
	defer lock.Close()
	if e = unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		return e
	}
	objects, e := catalog.Scan(old, legacy)
	if e != nil {
		return e
	}
	if len(objects) == 0 {
		return errors.New("no live legacy objects")
	}
	history, e := catalog.Forgotten(old, legacy)
	if e != nil {
		return e
	}
	seen := map[string]bool{}
	for _, p := range projects {
		if e = verifyProject(p, old, legacy); e != nil {
			return e
		}
		if e = forgotten(p, history); e != nil {
			return e
		}
		wt, e := checkID(p)
		if e != nil {
			return e
		}
		if wt != "" && seen[wt] {
			return errors.New("duplicate worktree ID")
		}
		seen[wt] = true
	}
	var targets map[string]string
	applying := action == "apply" || action == "rollback"
	if applying {
		if e = backup(old, dir, false); e != nil {
			return e
		}
		if _, e = os.Lstat(fresh); e != nil {
			return e
		}
		unlock, e := core.Lock(fresh)
		if e != nil {
			return e
		}
		defer unlock()
		targets, e = catalog.Targets(fresh, id, objects)
		if e != nil {
			return e
		}
		if e = receipt(dir, id, legacy, targets, false); e != nil {
			return e
		}
	}
	if applying {
		for _, o := range objects {
			if e = checkExposure(dir, targets[o.Store+"/"+o.Key], o.Snapshot.Hash); e != nil {
				return e
			}
		}
	}
	changes, e := inspect(projects, objects, old, legacy, dir, targets, action, keep)
	if e != nil {
		return e
	}
	for _, c := range changes {
		if e = c.validate(dir); e != nil {
			return e
		}
	}
	fmt.Printf("%d live objects, %d links, %d worktrees\n", len(objects), len(changes), len(projects))
	if action == "scan" {
		return nil
	}
	if action == "prepare" {
		if len(changes) == 0 {
			return errors.New("verify legacy project using a linked worktree")
		}
		if e = backup(old, dir, true); e != nil {
			return e
		}
		unlock, e := core.Lock(fresh)
		if e != nil {
			return e
		}
		defer unlock()
		targets, e = catalog.Prepare(fresh, id, objects)
		if e != nil {
			return e
		}
		return receipt(dir, id, legacy, targets, true)
	}
	for _, c := range changes {
		if e = verifyProject(c.project, old, legacy); e != nil {
			return e
		}
		if e = c.switchLink(action, dir); e != nil {
			return fmt.Errorf("%q in %q: %w", c.object.Key, c.project.Root, e)
		}
	}
	return backup(old, dir, false)
}

func receipt(dir, id, legacy string, targets map[string]string, create bool) error {
	r := record{id, legacy, targets, map[string]string{}}
	for key, path := range targets {
		meta := filepath.Dir(filepath.Dir(path))
		rel := filepath.Join("files", strings.SplitN(key, "/", 2)[1], ".stowaway")
		store := strings.TrimSuffix(meta, "/"+rel)
		for _, file := range []string{filepath.Join(store, "id"), filepath.Join(meta, "generation")} {
			data, e := core.Read(filepath.Dir(file), filepath.Base(file))
			if e != nil {
				return e
			}
			r.Identities[file] = string(data.Data)
		}
	}
	return save(dir, "targets.json", r, create)
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
