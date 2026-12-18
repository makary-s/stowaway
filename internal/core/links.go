package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
)

// A fresh directory for every activation prevents old links reaching a later target.
func active(data, meta string) (string, error) {
	dir, err := openDir(filepath.Join(data, meta), false)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	f := os.NewFile(uintptr(dir), meta)
	defer f.Close()
	names, err := f.Readdirnames(-1)
	if err != nil {
		return "", err
	}
	var live string
	for _, n := range names {
		if !strings.HasPrefix(n, "live-") {
			continue
		}
		if !validID(strings.TrimPrefix(n, "live-")) {
			return "", errors.New("invalid live directory")
		}
		v, e := Read(data, filepath.Join(meta, n, "data"))
		if e != nil {
			return "", e
		}
		if v.Hash == "" {
			continue
		}
		if live != "" {
			return "", errors.New("multiple active targets")
		}
		live = n
	}
	return live, nil
}
func (s session) activate(meta string) (string, error) {
	id, e := UUID()
	if e != nil {
		return "", e
	}
	name := "live-" + id
	fd, e := openDir(filepath.Join(s.data, meta), false)
	if e != nil {
		return "", e
	}
	defer unix.Close(fd)
	if e = unix.Mkdirat(fd, name, 0700); e != nil {
		return "", e
	}
	dst, e := unix.Openat(fd, name, dirFlags, 0)
	if e != nil {
		return "", e
	}
	defer unix.Close(dst)
	if e = installAt(fd, "copy", dst, "data", true); e != nil {
		return "", e
	}
	return name, nil
}
func (s *session) linkOperation(r *Result, meta, gen, live string, b binding, raw Snapshot) error {
	key := r.Path
	state := filepath.Join(meta, "state.json")
	file := filepath.Join(meta, "copy")
	if live != "" {
		file = filepath.Join(meta, live, "data")
	}
	target := filepath.Join(s.data, file)
	if gen == "" || s.store == "" {
		r.Status = "forgotten"
		return errors.New("no current object; keep private and reconnect explicitly")
	}
	check := func() error {
		if e := s.checkDestination(meta, gen, live, raw); e != nil {
			return e
		}
		if err := s.Revalidate(); err != nil {
			return err
		}
		validate := s.CheckLink
		if live == "" && (s.Verb == "doctor" || s.Verb == "forget") {
			if fi, _ := os.Lstat(filepath.Join(s.Root, key)); fi != nil && fi.Mode()&os.ModeSymlink == 0 {
				validate = s.Check
			}
		}
		if err := validate(key, s.Force); err != nil {
			return err
		}
		id, e := identifier(s.data, filepath.Join(meta, "generation"), false)
		if e != nil || id != gen {
			return errors.New("object generation changed")
		}
		return nil
	}
	if e := check(); e != nil {
		return e
	}
	shared, e := Read(s.data, file)
	if e != nil {
		return e
	}
	if shared.Hash == "" {
		return errors.New("missing shared content")
	}
	if e := s.validateDelivery(gen, shared.Hash); e != nil {
		return e
	}

	local, e := ReadEntry(s.Root, key)
	if e != nil {
		return e
	}
	paused := strings.HasPrefix(b.Base, "paused:") && local.Link == ""
	oldBase := strings.TrimPrefix(b.Base, "paused:")
	r.Target = local.Link
	linked := live != "" && local.Link == target
	obsolete := false
	if local.Link != "" && !linked {
		oldDir := filepath.Dir(local.Link)
		oldName := filepath.Base(oldDir)
		if live == "" && filepath.Dir(oldDir) == filepath.Join(s.data, meta) && filepath.Base(local.Link) == "data" && strings.HasPrefix(oldName, "live-") && validID(oldName[5:]) {
			retired, err := Read(s.data, filepath.Join(meta, "retired", oldName))
			if err != nil {
				return err
			}
			_, absent := os.Lstat(oldDir)
			obsolete = string(retired.Data) == gen && os.IsNotExist(absent)
		}
		if !obsolete {
			return s.foreignLink(r, local, shared, meta, file, target, gen, live, raw, b, check)
		}
	}
	r.Status = classify(oldBase, local.Hash, shared.Hash)
	if linked {
		r.Status = "linked"
	} else if obsolete {
		r.Status = "broken"
	} else if paused {
		r.ContentState = r.Status
		r.Status = "paused"
	}
	if err := s.review(r, gen, live, raw, local, shared); err != nil {
		return err
	}
	if s.Verb == "status" || s.Verb == "diff" {
		if !s.Editor && s.Verb == "diff" && !linked && shared.Hash != local.Hash {
			return s.comparison(r, shared, local)
		}
		return nil
	}
	if s.Verb == "doctor" {
		if obsolete {
			r.Action = "repair with pull or doctor --fix"
		} else if b.Base == "" {
			r.Action = "missing metadata; inspect before reconnecting"
		} else if r.Status == "conflict" {
			r.Action = "inspect diff and choose a version"
		}
		if !s.Fix || !obsolete {
			return nil
		}
	}
	if paused && s.Verb != "resume" {
		if s.Verb == "pull" || s.Verb == "push" {
			return nil
		}
		return errors.New("paused; use link resume first")
	}
	if s.Verb == "resume" && linked && strings.HasPrefix(b.Base, "paused:") {
		s.Verb = "pull"
	}
	if s.Verb == "resume" && !paused {
		return errors.New("not paused")
	}
	if s.Verb == "pause" && !linked {
		return errors.New("pause requires an active link")
	}
	if (s.Verb == "off" || s.Verb == "forget") && !linked && b.Base == "" {
		return errors.New("unbound file retained; run from a connected worktree")
	}
	if s.Verb == "off" && live == "" {
		return errors.New("already using copies")
	}
	if s.Verb == "add" {
		return errors.New("already managed")
	}
	if s.Verb == "push" {
		if linked {
			return nil
		}
		return errors.New("link strategy changed; inspect and pull")
	}
	if s.Verb == "pull" && s.UpdateOnly && local.Hash == "" {
		return nil
	}
	if s.Verb == "forget" && (!linked && local.Hash != shared.Hash) {
		return errors.New("retain both versions; synchronize before forgetting")
	}
	if s.Verb == "on" && live == "" && (local.Hash != shared.Hash || b.Base == "") {
		return errors.New("synchronize the copy before linking")
	}
	if s.Verb == "off" && !linked && local.Hash != shared.Hash && !s.UseShared {
		return errors.New("resolve local differences before link off")
	}
	if s.Verb == "resume" && local.Hash == "" {
		return errors.New("paused copy missing")
	}
	if s.Verb == "resume" && live != "" && local.Hash != shared.Hash && !s.UseLocal && !s.UseShared {
		return errors.New("choose --use-local or --use-shared")
	}
	if live != "" && !linked && (s.Verb == "pull" || s.Verb == "on") && local.Hash != "" && (b.Base == "" || local.Hash != shared.Hash && local.Hash != b.Base) {
		return errors.New("private or modified copy retained")
	}
	if live != "" && s.Verb != "off" {
		copy, e := Read(s.data, filepath.Join(meta, "copy"))
		if e != nil {
			return e
		}
		if copy.Hash != "" {
			return errors.New("interrupted transition; repeat link off --yes")
		}
	}
	r.Generation = gen
	r.Version = shared.Hash
	r.StrategyChanged = (s.Verb == "on" && live == "") || s.Verb == "off"
	r.Action = s.Verb
	if obsolete {
		r.Action = "repair"
	}
	if !s.write {
		return nil
	}
	if s.wt == "" {
		s.wt, e = s.saveID()
		if e != nil {
			return e
		}
	}
	save := func(base string) error {
		data, e := json.Marshal(binding{s.ID, s.store, gen, s.wt, base})
		if e != nil {
			return e
		}
		next := NewSnapshot(data, 0600)
		if e = s.replaceState(state, raw, next); e != nil {
			return e
		}
		raw = next
		return nil
	}
	install := func(next Snapshot) error {
		if local.Hash == next.Hash {
			return nil
		}
		return ReplaceChecked(s.Root, key, local, next, func() error {
			if e := check(); e != nil {
				return e
			}
			now, e := Read(s.data, file)
			if e != nil || now.Hash != shared.Hash {
				return errors.New("shared version changed")
			}
			return nil
		})
	}
	switch s.Verb {
	case "pause":
		if e = save("paused:" + shared.Hash); e != nil {
			return e
		}
		return install(shared)
	case "resume":
		if live == "" {
			return save(oldBase)
		}
		if s.UseLocal && local.Hash != shared.Hash {
			if e = ReplaceChecked(s.data, file, shared, local, check); e != nil {
				return e
			}
			shared = local
		}
	case "forget":
		if linked {
			if e = install(shared); e != nil {
				return e
			}
		}
		object, e := Read(s.data, meta)
		if e != nil {
			return e
		}
		now, e := Read(s.data, file)
		if e != nil || now.Hash != shared.Hash {
			return errors.New("shared version changed")
		}
		for name, item := range object.Tree {
			if name == "generation" || name == "retired" && item.Mode.IsDir() || name == "copy" && live == "" || live == "" && strings.HasPrefix(name, "copy/") || live != "" && (name == live || name == live+"/data" || strings.HasPrefix(name, live+"/data/")) {
				continue
			}
			if id, ok := strings.CutPrefix(name, "retired/live-"); ok && validID(id) && string(item.Data) == gen {
				continue
			}
			return fmt.Errorf("unexpected data at %q; preserve before forgetting", name)
		}
		if e = RemoveChecked(s.data, meta, object, func() error {
			if err := check(); err != nil {
				return err
			}
			current, err := Read(s.Root, key)
			if err != nil || current.Hash != shared.Hash {
				return errors.New("local file changed during forget")
			}
			return nil
		}); e != nil {
			return e
		}
		if raw.Hash != "" {
			return RemoveChecked(s.State, state, raw, s.Revalidate)
		}
		return nil
	case "on":
		if live == "" {
			live, e = s.activate(meta)
			if e != nil {
				return e
			}
			file = filepath.Join(meta, live, "data")
			target = filepath.Join(s.data, file)
		}
	case "off":
		copyKey := filepath.Join(meta, "copy")
		copy, e := Read(s.data, copyKey)
		if e != nil {
			return e
		}
		if copy.Hash == "" {
			if e = ReplaceChecked(s.data, copyKey, copy, shared, check); e != nil {
				return e
			}
		} else if copy.Hash != shared.Hash {
			if !s.UseShared {
				return errors.New("both versions retained; retry link off --yes --use-shared to keep the live version and preserve the previous copy separately")
			}
			id, e := UUID()
			if e != nil {
				return e
			}
			recovery := filepath.Join("recovery", id)
			if e = Replace(s.data, recovery, Snapshot{}, copy); e != nil {
				return e
			}
			r.Action = "previous copy preserved at " + filepath.Join(s.data, recovery)
			if e = ReplaceChecked(s.data, copyKey, copy, shared, check); e != nil {
				return e
			}
		}
		if linked {
			if e = install(shared); e != nil {
				return e
			}
		}
		base := shared.Hash
		if !linked && local.Hash != shared.Hash {
			base = oldBase
			if base == "" {
				return errors.New("private file retained; finish from linked worktree")
			}
		}
		if e = save(base); e != nil {
			return e
		}
		marker := filepath.Join(meta, "retired", live)
		prev, e := Read(s.data, marker)
		if e != nil {
			return e
		}
		if e = Replace(s.data, marker, prev, NewSnapshot([]byte(gen), 0600)); e != nil {
			return e
		}
		dir := filepath.Join(meta, live)
		obj, e := Read(s.data, dir)
		if e != nil {
			return e
		}
		if len(obj.Tree) == 0 || obj.Tree["data"].Hash != shared.Hash {
			return fmt.Errorf("changed target retained at %s", target)
		}
		for k := range obj.Tree {
			if k != "data" && !strings.HasPrefix(k, "data/") {
				return errors.New("unexpected data alongside link target")
			}
		}
		return RemoveChecked(s.data, dir, obj, func() error {
			if e := check(); e != nil {
				return e
			}
			v, e := Read(s.data, copyKey)
			if e != nil || v.Hash != shared.Hash {
				return errors.New("new copy changed before retirement")
			}
			return nil
		})
	}
	if live != "" {
		if e = install(LinkSnapshot(target)); e != nil {
			return e
		}
	} else if obsolete {
		if e = install(shared); e != nil {
			return e
		}
	} else {
		return errors.New("copy requires explicit link on")
	}
	return save(shared.Hash)
}
