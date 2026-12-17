package core

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type Setting struct {
	Mode   string `json:"mode"`
	Source string `json:"source"`
}

func xdgPath(variable, fallback, suffix string) (string, error) {
	dir := os.Getenv(variable)
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, fallback)
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%s must be absolute", variable)
	}
	return filepath.Join(dir, suffix), nil
}

func validSyncMode(mode string) bool { return mode == "manual" || mode == "safe" || mode == "auto" }

func readSetting(root, source string) (Setting, error) {
	v, err := Read(root, "sync")
	if err != nil || v.Hash == "" {
		return Setting{}, err
	}
	mode := string(v.Data)
	if !validSyncMode(mode) {
		return Setting{}, fmt.Errorf("invalid %s sync setting", source)
	}
	return Setting{Mode: mode, Source: source}, nil
}

func Effective(p Project) (Setting, error) {
	if p.State != "" {
		local, err := readSetting(p.State, "local")
		if err != nil || local.Mode != "" {
			return local, err
		}
	}
	config, err := xdgPath("XDG_CONFIG_HOME", ".config", "stowaway-v2")
	if err != nil {
		return Setting{}, err
	}
	global, err := readSetting(config, "global")
	if err != nil || global.Mode != "" {
		return global, err
	}
	return Setting{Mode: "safe", Source: "default"}, nil
}

func Configure(p Project, mode string, global, unset bool) (Setting, error) {
	if unset && mode != "" || !unset && !validSyncMode(mode) {
		return Setting{}, errors.New("expected sync manual, safe or auto, or --unset sync without a value")
	}
	root := p.State
	if global {
		p = Project{}
		var err error
		root, err = xdgPath("XDG_CONFIG_HOME", ".config", "stowaway-v2")
		if err != nil {
			return Setting{}, err
		}
	} else if root == "" {
		return Setting{}, errors.New("expected a worktree for local sync")
	}
	old, err := Read(root, "sync")
	if err != nil {
		return Setting{}, err
	}
	if old.Mode.IsDir() {
		return Setting{}, errors.New("sync must be a regular file")
	}
	if unset {
		if old.Hash != "" {
			if p.MountID != "" {
				err = RemoveChecked(p.Root, filepath.Join(arcState, "sync"), old, p.Revalidate)
			} else {
				err = RemoveChecked(root, "sync", old, nil)
			}
		}
	} else {
		next := NewSnapshot([]byte(mode), 0600)
		if global {
			err = Replace(root, "sync", old, next)
		} else {
			err = (session{Project: p}).replaceState("sync", old, next)
		}
	}
	if err != nil {
		return Setting{}, err
	}
	return Effective(p)
}

type Candidate struct {
	ID, Root, Problem string
}

func cacheDir(projectID string) (string, error) {
	if !storeName.MatchString(projectID) {
		return "", errors.New("invalid project identity")
	}
	return xdgPath("XDG_CACHE_HOME", ".cache", filepath.Join("stowaway", "worktrees", projectID))
}

func candidate(id string, v Snapshot) Candidate {
	root, ambiguous := strings.CutPrefix(string(v.Data), "!")
	c := Candidate{ID: id, Root: root}
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || strings.IndexByte(root, 0) >= 0 {
		c.Problem = "invalid cached worktree path"
	} else if ambiguous {
		c.Problem = "duplicate worktree UUID: separate the copies and clear this cache entry"
	}
	return c
}

func stillRegistered(c Candidate, projectID string) (bool, error) {
	if _, err := os.Lstat(c.Root); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	prev, err := Discover(c.Root, false)
	if err != nil {
		return false, fmt.Errorf("cannot verify previous worktree %q: %w", c.Root, err)
	}
	if prev.ID != projectID || prev.Root != c.Root {
		return false, nil
	}
	other, err := identifier(prev.State, "id", false)
	return other == c.ID, err
}

func Register(p Project, id string) error { return checkAddress(p, id, true) }
func checkAddress(p Project, id string, register bool) error {
	if !validID(id) || !filepath.IsAbs(p.Root) {
		return errors.New("invalid worktree identity")
	}
	root, err := cacheDir(p.ID)
	if err != nil {
		return err
	}
	if err = p.Revalidate(); err != nil {
		return err
	}
	actual, err := identifier(p.State, "id", false)
	if err != nil {
		return err
	}
	if actual != id {
		return errors.New("worktree identity changed")
	}
	unlock, err := Lock(root)
	if err != nil {
		return err
	}
	defer unlock()
	old, err := Read(root, id)
	if err != nil {
		return err
	}
	if old.Hash != "" {
		c := candidate(id, old)
		if c.Problem != "" {
			return fmt.Errorf("%s: %s", id, c.Problem)
		}
		if c.Root == p.Root {
			return nil
		}
		duplicate, err := stillRegistered(c, p.ID)
		if err != nil {
			return err
		}
		if duplicate {
			// Keep the last confirmed address but suspend delivery to both copies.
			marked := NewSnapshot([]byte("!"+c.Root), 0600)
			if e := Replace(root, id, old, marked); e != nil {
				return e
			}
			return fmt.Errorf("%s: %s", id, candidate(id, marked).Problem)
		}
	}
	if !register {
		return nil
	}
	return Replace(root, id, old, NewSnapshot([]byte(p.Root), 0600))
}

func Known(projectID string) ([]Candidate, error) {
	root, err := cacheDir(projectID)
	if err != nil {
		return nil, err
	}
	fd, err := openDir(root, false)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	dir := os.NewFile(uintptr(fd), root)
	defer dir.Close()
	names, err := dir.Readdirnames(-1)
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []Candidate
	for _, id := range names {
		if !validID(id) {
			continue
		}
		v, e := readAt(fd, id)
		if e != nil {
			out = append(out, Candidate{ID: id, Problem: e.Error()})
			continue
		}
		if v.Hash != "" {
			out = append(out, candidate(id, v))
		}
	}
	return out, nil
}
