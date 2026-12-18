package core

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

type Project struct{ Root, Scope, State, ID, MountID string }

func runGit(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	// A caller running in a Git hook can inherit another worktree's index.
	for _, entry := range os.Environ() {
		name, _, _ := strings.Cut(entry, "=")
		switch name {
		case "GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_PREFIX", "GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS":
			continue
		}
		cmd.Env = append(cmd.Env, entry)
	}
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSuffix(string(out), "\n"), nil
}

func gitNoMatch(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == 1
}

var errOutsideProject = errors.New("expected a Git worktree or Arc mount")

func Discover(cwd string, write bool) (Project, error) {
	cwd, err := filepath.Abs(cwd)
	if err != nil {
		return Project{}, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return Project{}, err
	}
	if arc, err := discoverArc(cwd); err != nil || arc.MountID != "" {
		return arc, err
	}
	root, err := runGit(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == 128 {
			for dir := cwd; ; dir = filepath.Dir(dir) {
				if _, e := os.Lstat(filepath.Join(dir, ".git")); !os.IsNotExist(e) {
					break
				}
				if dir == filepath.Dir(dir) {
					return Project{}, errOutsideProject
				}
			}
		}
		return Project{}, fmt.Errorf("cannot discover project: %w", err)
	}
	scope, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(scope) {
		return Project{}, errors.New("outside Git worktree")
	}
	if scope == "." {
		scope = ""
	} else if err := validGitKey(scope); err != nil {
		return Project{}, err
	}
	dir, err := runGit(root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return Project{}, err
	}
	common, err := runGit(root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return Project{}, err
	}
	for _, path := range []string{filepath.Join(dir, "stowaway"), filepath.Join(dir, "stowaway", "v2")} {
		info, err := os.Lstat(path)
		if err == nil && !info.IsDir() {
			return Project{}, fmt.Errorf("unsafe worktree state directory %q", path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return Project{}, err
		}
	}
	id, err := gitProjectID(root, common, write)
	if err != nil {
		return Project{}, err
	}
	return Project{Root: root, Scope: scope, State: filepath.Join(dir, "stowaway", "v2"), ID: id}, nil
}

var gitUUID = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func gitProjectID(root, common string, write bool) (string, error) {
	config := filepath.Join(common, "config")
	address, err := runGit(root, "config", "--file", config, "--get", "remote.origin.url")
	if err == nil {
		if address == "" {
			return "", errors.New("empty Git origin")
		}
		return gitOrigin(address, filepath.Dir(common))
	}
	if !gitNoMatch(err) {
		return "", err
	}
	// Git serializes config writes, but two worktrees can race on first read.
	if write {
		unlock, err := Lock(common)
		if err != nil {
			return "", err
		}
		defer unlock()
	}
	const key = "stowaway.v2id"
	id, err := runGit(root, "config", "--file", config, "--get-all", key)
	if err == nil {
		if !gitUUID.MatchString(id) {
			return "", errors.New("invalid Git project UUID")
		}
		return "git-" + id, nil
	}
	if !gitNoMatch(err) {
		return "", err
	}
	if !write {
		return hashKey("uninitialized", common), nil
	}
	id, err = UUID()
	if err != nil {
		return "", err
	}
	info, err := os.Lstat(config)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("unsafe Git config for project identity")
	}
	if _, err := runGit(root, "config", "--file", config, key, id); err != nil {
		return "", err
	}
	return "git-" + id, nil
}

func hashKey(kind, value string) string {
	return fmt.Sprintf("git-%s-%x", kind, sha256.Sum256([]byte(value)))
}

// Only the portion before the first non-IPv6 colon can contain a username.
// The repository path itself can contain both '@' and ':'.
var scpOrigin = regexp.MustCompile(`(?s)^(?:[^/:]+@)?(\[[^\]/]+\]|[^/:]+):(.+)$`)
var remoteHelper = regexp.MustCompile(`^[a-zA-Z0-9+.-]+::`)

var gitURLSpecial = regexp.MustCompile("%[[:xdigit:]]{2}|[%?#]")

const absoluteSCP = "scp-absolute"

func gitOrigin(address, root string) (string, error) {
	if !strings.Contains(address, "://") {
		if remoteHelper.MatchString(address) {
			return "", errors.New("Unsupported Git remote helper.")
		}
		if m := scpOrigin.FindStringSubmatch(address); m != nil {
			service := ""
			if strings.HasPrefix(m[2], "/") {
				service = absoluteSCP
			}
			// SCP paths are literal. A percent escape here names a different
			// repository from the decoded path in an SSH URL.
			return networkOrigin(m[1], (&url.URL{Path: m[2]}).EscapedPath(), service)
		}
		return localOrigin(address, root)
	}
	scheme, _, _ := strings.Cut(address, "://")
	switch strings.ToLower(scheme) {
	case "file", "ssh", "git":
		// Git decodes nonzero %HH escapes once. It treats stray percent
		// signs, %00, '?' and '#' as literal path characters.
		address = gitURLSpecial.ReplaceAllStringFunc(address, func(s string) string {
			if len(s) == 1 || s == "%00" {
				return url.PathEscape(s)
			}
			return s
		})
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", errors.New("Invalid Git origin URL.")
	}
	if u.Scheme == "file" {
		if (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || !filepath.IsAbs(u.Path) {
			return "", errors.New("Invalid local Git origin URL.")
		}
		return localOrigin(u.Path, root)
	}
	ports := map[string]string{"ssh": "22", "http": "80", "https": "443", "git": "9418"}
	standard, ok := ports[u.Scheme]
	if !ok {
		return "", errors.New("Unsupported Git origin scheme.")
	}
	service := ""
	if port := u.Port(); port != "" && port != standard {
		service = u.Scheme + ":" + port
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if u.Scheme == "ssh" || u.Scheme == "git" {
		// Git decodes the path before invoking the remote helper.
		u.RawPath = ""
	}
	return networkOrigin(host, u.EscapedPath(), service)
}

func networkOrigin(host, path, service string) (string, error) {
	repo := strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || repo == "" {
		return "", errors.New("Expected Git origin host and repository.")
	}
	host = strings.ToLower(host)
	return hashKey("origin", service+"\x00"+host+"\x00"+repo), nil
}

func localOrigin(path, root string) (string, error) {
	if !filepath.IsAbs(path) {
		path = root + "/" + path
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		path = resolved
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return hashKey("local", path), nil
}

func validGitKey(key string) error {
	if !fs.ValidPath(key) || key == "." || strings.IndexByte(key, 0) >= 0 {
		return fmt.Errorf("invalid worktree path %q", key)
	}
	for name := range strings.SplitSeq(key, "/") {
		if strings.EqualFold(name, ".git") || strings.EqualFold(name, ".stowaway") || strings.EqualFold(name, ".arc") || strings.HasPrefix(strings.ToLower(name), ".stowaway-") {
			return fmt.Errorf("protected metadata in %q", key)
		}
	}
	return nil
}

func (p Project) Key(arg string) (string, error) {
	arg = strings.TrimPrefix(arg, "./")
	if err := validGitKey(arg); err != nil {
		return "", err
	}
	key := filepath.Join(p.Scope, arg)
	if p.protected(key) {
		return "", errors.New("overlaps Arc state directory")
	}
	return key, nil
}

func (p Project) Check(key string, force bool) error {
	return p.checkPath(key, force, false, false)
}

func (p Project) CheckDir(key string, force bool) error {
	return p.checkPath(key, force, true, false)
}

func (p Project) CheckLink(key string, force bool) error {
	return p.checkPath(key, force, false, true)
}

func (p Project) checkPath(key string, force, directory, link bool) error {
	if p.protected(key) {
		return errors.New("overlaps Arc state directory")
	}
	if err := validGitKey(key); err != nil {
		return err
	}
	if p.Scope != "" && !strings.HasPrefix(key, p.Scope+"/") {
		return fmt.Errorf("outside current subtree: %q", key)
	}
	path := p.Root
	target := filepath.Join(p.Root, key)
	for name := range strings.SplitSeq(key, "/") {
		path = filepath.Join(path, name)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return err
		}
		if path == target {
			if info.IsDir() {
				directory = true
			} else if !info.Mode().IsRegular() && !(link && info.Mode()&os.ModeSymlink != 0) {
				return fmt.Errorf("expected regular file or directory at %q", key)
			}
			break
		}
		if !info.IsDir() {
			return fmt.Errorf("unsafe parent directory %q", path)
		}
		if _, err := os.Lstat(filepath.Join(path, ".git")); !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("cannot cross Git repository boundary at %q", path)
		}
	}
	if p.MountID != "" {
		return p.checkArcPath(key, directory && !link, force)
	}
	magic := ":(literal)"
	fold, err := runGit(p.Root, "config", "--bool", "--get", "core.ignorecase")
	if err != nil && !gitNoMatch(err) {
		return err
	}
	if fold == "true" {
		magic = ":(literal,icase)"
	}
	tracked, err := runGit(p.Root, "ls-files", "-z", "--", magic+key)
	if err != nil {
		return err
	}
	if tracked != "" {
		return fmt.Errorf("%q is tracked by Git", key)
	}
	if force {
		return nil
	}
	if directory && link {
		// Git tests the current type even with --no-index. A rule ending
		// in / may stop matching immediately after replacing a directory.
		match, e := runGit(p.Root, "check-ignore", "-v", "--", "./"+key)
		if e != nil && !gitNoMatch(e) {
			return e
		}
		rule, _, _ := strings.Cut(match, "\t")
		if strings.HasSuffix(rule, "/") {
			parent := filepath.Dir(key)
			if parent == "." {
				return fmt.Errorf("directory-only ignore rule cannot protect a link at %q", key)
			}
			key = parent
		}
	} else if directory {
		key += "/"
	}
	_, err = runGit(p.Root, "check-ignore", "-q", "--", "./"+key)
	if gitNoMatch(err) {
		return fmt.Errorf("%q is not ignored by Git (use --force to override)", key)
	}
	return err
}
