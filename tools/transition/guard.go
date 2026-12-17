package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"stowaway/internal/core"
	"strings"
)

var uuidPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func verifyProject(p core.Project, old, legacy string) error {
	if p.MountID != "" {
		// The v1 Arc resolver used the repository name verbatim. V2 hashes that same name.
		if legacy != "arcadia" || p.ID != fmt.Sprintf("arc-%x", sha256.Sum256([]byte(legacy))) {
			return errors.New("expected the v1 arcadia project")
		}
		return nil
	}
	var idx struct{ Repositories, Origins map[string]string }
	data, e := core.Read(old, ".stowaway/projects.json")
	if e != nil || json.Unmarshal(data.Data, &idx) != nil {
		return errors.New("missing legacy Git identity index")
	}
	git := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", args...)
		cmd.Dir = p.Root
		cmd.Env = []string{}
		for _, v := range os.Environ() {
			if !strings.HasPrefix(v, "GIT_") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		return cmd.Output()
	}
	common, e := git("rev-parse", "--path-format=absolute", "--git-common-dir")
	if e != nil {
		return e
	}
	raw, e := git("config", "--file", filepath.Join(strings.TrimSuffix(string(common), "\n"), "config"), "--no-includes", "--get-all", "stowaway.id")
	id := strings.ToLower(strings.TrimSuffix(string(raw), "\n"))
	origin := strings.Replace(p.ID, "git-", "git%2F", 1)
	origin = strings.Replace(origin, "-", "%2F", 1)
	if e != nil || !uuidPattern.MatchString(id) || idx.Repositories[id] != legacy || idx.Origins[origin] != legacy {
		return errors.New("unverified legacy Git repository or origin")
	}
	return nil
}

func stateRoot(p core.Project) (string, string) {
	if p.MountID != "" {
		return p.Root, ".cache/stowaway/v2"
	}
	return filepath.Dir(filepath.Dir(p.State)), "stowaway/v2"
}
func checkID(p core.Project) (string, error) {
	v, e := core.Read(p.State, "id")
	if e != nil {
		return "", e
	}
	id := string(v.Data)
	if v.Hash != "" && !uuidPattern.MatchString(id) {
		return "", errors.New("invalid worktree UUID")
	}
	if id != "" {
		list, e := core.Known(p.ID)
		if e != nil {
			return "", e
		}
		for _, candidate := range list {
			if candidate.ID == id && (candidate.Problem != "" || candidate.Root != p.Root) {
				return "", errors.New("ambiguous worktree UUID")
			}
		}
	}
	return id, nil
}

type binding struct{ Project, Store, Generation, WT, Base string }

func (c change) validate(dir string) error {
	p, key := c.project, c.object.Key
	id, e := checkID(p)
	if e != nil {
		return e
	}
	stamp, e := core.Read(dir, stampKey(p))
	if e != nil {
		return e
	}
	if stamp.Hash != "" && (id == "" || string(stamp.Data) != id) || stamp.Hash == "" && c.target != "" && c.current == c.target {
		return errors.New("worktree identity differs from transition journal")
	}
	raw, e := core.Read(p.State, filepath.Join("files", key, ".stowaway/state.json"))
	if e != nil || raw.Hash == "" {
		return e
	}
	var b binding
	if c.target == "" || id == "" || json.Unmarshal(raw.Data, &b) != nil || len(b.Base) != 64 {
		return errors.New("unexpected binding or paused worktree")
	}
	meta := filepath.Dir(filepath.Dir(c.target))
	sid, e := core.Read(strings.TrimSuffix(meta, "/"+filepath.Join("files", key, ".stowaway")), "id")
	if e != nil {
		return e
	}
	gen, e := core.Read(meta, "generation")
	if e != nil {
		return e
	}
	if b.WT != id || b.Project != p.ID || b.Store != string(sid.Data) || b.Generation != string(gen.Data) {
		return errors.New("binding changed")
	}
	return nil
}

func stampKey(p core.Project) string {
	return fmt.Sprintf("worktrees/%x", sha256.Sum256([]byte(p.Root)))
}
func (c change) identify(dir string) error {
	p := c.project
	if e := c.validate(dir); e != nil {
		return e
	}
	id, e := checkID(p)
	if e != nil {
		return e
	}
	if id == "" {
		id, e = core.UUID()
		if e != nil {
			return e
		}
		root, base := stateRoot(p)
		if e = core.ReplaceChecked(root, filepath.Join(base, "id"), core.Snapshot{}, core.NewSnapshot([]byte(id), 0600), p.Revalidate); e != nil {
			return e
		}
	}
	key := stampKey(p)
	stamp, e := core.Read(dir, key)
	if e != nil {
		return e
	}
	if stamp.Hash == "" {
		return core.Replace(dir, key, stamp, core.NewSnapshot([]byte(id), 0600))
	}
	if string(stamp.Data) != id {
		return errors.New("worktree replaced")
	}
	return nil
}

// Until a verified link has exposed this version, nothing should have edited it.
func checkExposure(dir, path, hash string) error {
	key := exposureKey(path)
	v, e := core.Read(dir, key)
	if e != nil {
		return e
	}
	if v.Hash != "" {
		return save(dir, key, path, false)
	}
	data, e := core.Read(filepath.Dir(path), "data")
	if e != nil || data.Hash != hash {
		return errors.New("unexposed target differs from prepared data")
	}
	return nil
}
func exposureKey(path string) string { return fmt.Sprintf("exposed/%x", sha256.Sum256([]byte(path))) }

func forgotten(p core.Project, keys []string) error {
	for _, key := range keys {
		if _, e := p.Key(key); e != nil {
			return e
		}
		label := "forgotten, left untouched"
		info, e := os.Lstat(filepath.Join(p.Root, key))
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		if e == nil && info.Mode()&os.ModeSymlink != 0 {
			label = "forgotten link, possibly broken, inspect manually"
		}
		fmt.Printf("%q %q %s\n", p.Root, key, label)
	}
	return nil
}
