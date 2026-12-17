package core

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

const arcState = ".cache/stowaway/v2"

func discoverArc(cwd string, args ...string) (Project, error) {
	return resolveArc(cwd, nil, args...)
}

func resolveArc(cwd string, paths *[]string, args ...string) (Project, error) {
	config := os.Getenv("XDG_CONFIG_HOME")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Project{}, err
		}
		config = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(config) {
		return Project{}, errors.New("expected absolute config directory")
	}
	resolver := filepath.Join(config, "stowaway-v2/plugins/arc/resolve")
	if _, err := os.Stat(resolver); errors.Is(err, fs.ErrNotExist) {
		return Project{}, nil
	} else if err != nil {
		return Project{}, err
	}
	cmd := exec.Command(resolver, args...)
	cmd.Dir = cwd
	out, err := cmd.Output()
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if exit.ExitCode() == 1 && len(exit.Stderr) == 0 {
			return Project{}, nil
		}
		return Project{}, fmt.Errorf("Arc provider failed: %s", strings.TrimSpace(string(exit.Stderr)))
	}
	if err != nil {
		return Project{}, err
	}
	var meta struct {
		Root, State, ID, Ignore string
		Paths                   []string
		MountID                 string `json:"mount_id"`
	}
	if json.Unmarshal(out, &meta) != nil || meta.ID == "" || meta.MountID == "" || meta.State != arcState || meta.Ignore != ".arcignore" || !filepath.IsAbs(meta.Root) {
		return Project{}, errors.New("invalid Arc mount identity")
	}
	if paths != nil {
		if meta.Paths == nil {
			return Project{}, errors.New("Arc provider returned no candidate list")
		}
		*paths = meta.Paths
	}
	root, err := filepath.EvalSymlinks(meta.Root)
	if err != nil {
		return Project{}, err
	}
	scope, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(scope) {
		return Project{}, errors.New("outside Arc mount")
	}
	if scope == "." {
		scope = ""
	} else if err := validGitKey(scope); err != nil {
		return Project{}, err
	}
	p := Project{Root: root, State: filepath.Join(root, arcState), ID: fmt.Sprintf("arc-%x", sha256.Sum256([]byte(meta.ID))), Scope: scope, MountID: meta.MountID}
	if err := p.checkArcState(); err != nil {
		return Project{}, err
	}
	if err := p.requireIgnored(meta.Ignore, arcState, true); err != nil {
		return Project{}, err
	}
	return p, nil
}

func (p Project) checkArcState() error {
	path := p.Root
	for part := range strings.SplitSeq(arcState, "/") {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || info.Mode().Perm()&0022 != 0 {
			return fmt.Errorf("unsafe Arc state directory %q", path)
		}
	}
	entries, err := os.ReadDir(p.State)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		// Revalidation runs while the initial UUID is staged in this directory.
		if id, ok := strings.CutPrefix(entry.Name(), ".stowaway-"); ok && entry.IsDir() && gitUUID.MatchString(id) {
			continue
		}
		if entry.Name() == "files" && entry.IsDir() || (entry.Name() == "id" || entry.Name() == "sync") && entry.Type().IsRegular() {
			continue
		}
		return fmt.Errorf("unexpected Arc state entry %q", entry.Name())
	}
	return nil
}

func (p Project) checkArc(args ...string) error {
	current, err := discoverArc(filepath.Join(p.Root, p.Scope), args...)
	if err != nil {
		return err
	}
	if p != current {
		return errors.New("Arc mount changed or unavailable")
	}
	return nil
}

func (p Project) Revalidate() error {
	if p.MountID != "" {
		return p.checkArc()
	}
	current, err := Discover(filepath.Join(p.Root, p.Scope), false)
	if err != nil {
		return err
	}
	if p != current {
		return errors.New("Git worktree changed")
	}
	return nil
}

func (p Project) protected(key string) bool {
	path := strings.ToLower(key)
	return p.MountID != "" && (path == ".cache" || path == ".cache/stowaway" || strings.HasPrefix(path, ".cache/stowaway/"))
}

// Arc does not expose a check-ignore command. Match rules at each directory
// boundary, including when a parent is still missing on a fresh checkout.
func (p Project) requireIgnored(filename, key string, directory bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	opts := IgnoreOptions{MatchBytes: true}
	cache := map[string][]rule{}
	load := func(root, dir string) error {
		file, err := Read(root, filepath.Join(dir, filename))
		if err != nil {
			return err
		}
		if file.Mode.IsDir() {
			return fmt.Errorf("expected regular %s", filename)
		}
		rules, err := parse(string(file.Data), opts)
		if err != nil {
			return err
		}
		cache[dir] = append(cache[dir], rules...)
		return nil
	}
	if err := load(home, ""); err != nil {
		return err
	}
	dir := ""
	for name := range strings.SplitSeq(key, "/") {
		if err := load(p.Root, dir); err != nil {
			return err
		}
		path := filepath.Join(dir, name)
		if ignored(cache, dir, path, directory || path != key, opts) {
			return nil
		}
		dir = path
	}
	return fmt.Errorf("%q is not ignored by Arc", key)
}

func (p Project) checkArcPath(key string, directory, force bool) error {
	if err := p.checkArc(key); err != nil {
		return err
	}
	if force {
		return nil
	}
	return p.requireIgnored(".arcignore", key, directory)
}

// Traverse just the local paths and their parents. Listing the root of a
// virtual checkout recursively would materialize the entire repository.
func (p Project) walkArc(start string, visit fs.WalkDirFunc) error {
	if start != filepath.Join(p.Root, p.Scope) {
		return errors.New("unexpected Arc traversal root")
	}
	var paths []string
	current, err := resolveArc(start, &paths, "walk", p.Scope)
	if err != nil {
		return err
	}
	if current != p {
		return errors.New("Arc mount changed or unavailable")
	}
	root, err := os.OpenRoot(start)
	if err != nil {
		return err
	}
	defer root.Close()
	slices.Sort(paths)
	// Keep each directory's descent decision, including SkipDir and symlinks.
	descend := map[string]bool{}
	for _, key := range paths {
		if !fs.ValidPath(key) || key == "." {
			return fmt.Errorf("invalid Arc status path %q", key)
		}
		if p.Scope != "" && !strings.HasPrefix(key, p.Scope+"/") {
			continue
		}
		if validGitKey(key) != nil || p.protected(key) {
			continue
		}
		rel := ""
		for name := range strings.SplitSeq(strings.TrimPrefix(key, p.Scope+"/"), "/") {
			rel = filepath.Join(rel, name)
			if allowed, seen := descend[rel]; seen {
				if !allowed {
					break
				}
				continue
			}
			info, err := root.Lstat(rel)
			if err != nil {
				if e := p.Revalidate(); e != nil {
					return e
				}
				if e := visit(filepath.Join(start, rel), nil, err); e != nil && e != fs.SkipDir {
					return e
				}
				descend[rel] = false
				break
			}
			err = visit(filepath.Join(start, rel), fs.FileInfoToDirEntry(info), nil)
			if err != nil && err != fs.SkipDir {
				return err
			}
			descend[rel] = info.IsDir() && err == nil
			if !descend[rel] {
				break
			}
		}
	}
	return nil
}
