package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

// Inspect a single ordinary file. Never traverse a second link, open a
// device or recursively snapshot a directory chosen by a foreign symlink.
func externalFile(path string) (Snapshot, error) {
	dir, name := filepath.Split(path)
	fd, err := openDir("/", false)
	if err != nil {
		return Snapshot{}, err
	}
	fd, err = descend(fd, strings.TrimPrefix(dir, "/"), false)
	if err != nil {
		return Snapshot{}, err
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err = unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return Snapshot{}, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		return Snapshot{}, errors.New("expected a direct link to a regular file")
	}
	return readSnapshotAt(fd, name, false)
}

func (s *session) foreignLink(r *Result, link, shared Snapshot, meta, file, target, gen, live string, raw Snapshot, b binding, check func() error) error {
	path := link.Link
	if !filepath.IsAbs(path) {
		path = filepath.Dir(filepath.Join(s.Root, r.Path)) + "/" + path
	}
	if live != "" {
		r.Expected = target
	}
	// Do not import data from a former generation or a different store.
	path = systemPath(path)
	home := systemPath(filepath.Dir(filepath.Dir(s.data)))
	rel, err := filepath.Rel(strings.ToLower(home), strings.ToLower(path))
	if err != nil || filepath.IsLocal(rel) || strings.Contains(path, "/.stowaway/") {
		r.Status = "obsolete"
		if s.Verb == "status" && !s.Editor {
			return nil
		}
		return errors.New("obsolete or unrelated store target retained; verify its generation before reconnecting")
	}
	r.External = true
	r.Status = "foreign"
	exact := s.ExplicitFile && s.arrival == nil && s.incoming == nil && !s.Editor && s.Expect == "" && len(s.Paths) == 1 && (s.Literal || !strings.ContainsAny(s.Paths[0], "*?["))
	if s.Editor || s.Expect != "" {
		return errors.New("inspect external link with the CLI")
	}
	if !exact {
		if s.Verb == "status" {
			return nil
		}
		return errors.New("external link retained; inspect a single exact path with status")
	}
	if live == "" || shared.Tree != nil || strings.HasPrefix(b.Base, "paused:") {
		if s.Verb == "status" {
			r.LinkContent = "not compared"
			return nil
		}
		return errors.New("expected an active shared file; external link retained")
	}
	if s.Verb == "push" && !s.UseLocal {
		return errors.New("external link retained; compare before choosing a version")
	}
	var source Snapshot
	switch s.Verb {
	case "restore": // Only replace the link. Its referent may be unavailable.
	case "push", "pull", "status", "diff":
		source, err = externalFile(path)
		if err != nil || source.Hash == "" {
			r.LinkContent = "unavailable"
			if errors.Is(err, os.ErrNotExist) || err == nil {
				r.Status = "broken"
				r.LinkContent = "target missing"
			}
			if s.Verb == "status" {
				return nil
			}
			return errors.New("external file unavailable or not a direct regular file; link retained")
		}
		r.LinkContent = "different"
		if source.Hash == shared.Hash {
			r.LinkContent = "identical"
		}
		if s.Verb == "status" {
			return nil
		}
		if s.Verb == "diff" {
			return s.comparison(r, shared, source)
		}
		if s.Verb == "pull" && source.Hash != shared.Hash {
			return errors.New("external and shared versions differ; link retained")
		}
	default:
		return errors.New("external link retained; inspect with status")
	}
	validate := func() error {
		if err := check(); err != nil {
			return err
		}
		current, err := active(s.data, meta)
		if err != nil || current != live {
			return errors.New("live target changed")
		}
		copy, err := Read(s.data, filepath.Join(meta, "copy"))
		if err != nil || copy.Hash != "" {
			return errors.New("interrupted link transition")
		}
		now, err := ReadEntry(s.Root, r.Path)
		if err != nil || now.Hash != link.Hash {
			return errors.New("link changed during review")
		}
		if source.Hash != "" {
			latest, err := externalFile(path)
			if err != nil || latest.Hash != source.Hash {
				return errors.New("external version changed")
			}
		}
		return nil
	}
	if err = validate(); err != nil {
		return err
	}
	r.Action = "reconnect"
	publish := s.Verb == "push" && shared.Hash != source.Hash
	if publish {
		r.Action = "publish-link"
	}
	if !s.write {
		return nil
	}
	if s.wt == "" {
		s.wt, err = s.saveID()
		if err != nil {
			return err
		}
	}
	if publish {
		if err = ReplaceChecked(s.data, file, shared, source, validate); err != nil {
			return err
		}
		shared = source
		r.Published = true
	}
	err = ReplaceChecked(s.Root, r.Path, link, LinkSnapshot(target), func() error {
		if err := validate(); err != nil {
			return err
		}
		now, err := Read(s.data, file)
		if err != nil || now.Hash != shared.Hash {
			return errors.New("shared version changed")
		}
		return nil
	})
	if err != nil {
		if publish {
			return fmt.Errorf("published, reconnect failed: %w", err)
		}
		return err
	}
	data, err := json.Marshal(binding{s.ID, s.store, gen, s.wt, shared.Hash})
	if err != nil {
		return err
	}
	if err = s.replaceState(filepath.Join(meta, "state.json"), raw, NewSnapshot(data, 0600)); err != nil {
		return fmt.Errorf("reconnected, binding not recorded: %w", err)
	}
	return nil
}
