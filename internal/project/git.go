package project

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"stowaway/internal/filesystem"
)

func gitProvider(rules yaml.Node) Provider {
	return Provider{
		Name: "git", vcsName: "Git",
		Resolve: func(cwd string) (Repository, bool, error) {
			repo, err := gitRepository(cwd)
			if err != nil || repo.Root == "" {
				return repo, false, err
			}
			repo.IgnoreCase, err = gitIgnoreCase(repo.Root, nil)
			return repo, true, err
		},
		Hook: gitHook(),
		ignore: func(root string) (ignoreConfig, error) {
			if rules.IsZero() {
				return gitIgnoreRules(root)
			}
			return decodeRules(rules)
		},
		tracked: gitTracked,
	}
}

// Git reads the personal file before the repository exclusions. Resolve
// both in the current worktree so conditional config and linked copies work.
func gitIgnoreRules(root string) (ignoreConfig, error) {
	rules := ignoreConfig{Files: stringList{".gitignore"}}
	cmd := exec.Command("git", "config", "--null", "--path", "--get", "core.excludesFile")
	cmd.Dir = root
	out, err := cmd.Output()
	path := strings.TrimSuffix(string(out), "\x00")
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 {
			return rules, fmt.Errorf("read Git core.excludesFile: %w", err)
		}
		dir := os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return rules, err
			}
			dir = home + "/.config"
		}
		path = dir + "/git/ignore"
	}
	if path != "" && path != os.DevNull {
		if !filepath.IsAbs(path) {
			// A symlink before ".." must be traversed by the filesystem.
			path = root + "/" + path
		}
		rules.GlobalFiles = append(rules.GlobalFiles, path)
	}
	exclude, err := runVCS(root, "git", "rev-parse", "--git-path", "info/exclude")
	if err != nil {
		return rules, err
	}
	if !filepath.IsAbs(exclude) {
		exclude = root + "/" + exclude
	}
	rules.GlobalFiles = append(rules.GlobalFiles, exclude)
	return rules, nil
}

func gitIgnoreCase(root string, env []string) (bool, error) {
	cmd := exec.Command("git", "config", "--type=bool", "--get", "core.ignoreCase")
	cmd.Dir = root
	cmd.Env = env
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return false, fmt.Errorf("read Git core.ignoreCase: %w", err)
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func gitTracked(root, key string, fold bool) (bool, error) {
	if tracked, err := gitIndexTracks(root, key, fold, nil); tracked || err != nil {
		return tracked, err
	}
	// Each enclosing worktree has an independent index, even for missing files.
	for {
		part, rest, ok := strings.Cut(key, "/")
		if !ok {
			return false, nil
		}
		root, key = filepath.Join(root, part), rest
		dir, err := filesystem.Entry(root)
		if err != nil || dir == nil {
			return false, err
		}
		if !dir.IsDir() {
			return false, fmt.Errorf("Expected a directory: %s", root)
		}
		marker, err := filesystem.Entry(filepath.Join(root, ".git"))
		if err != nil {
			return false, err
		}
		if marker == nil {
			continue
		}
		if !marker.IsDir() && !marker.Mode().IsRegular() {
			return false, fmt.Errorf("Invalid Git metadata in %s", root)
		}
		// Git hooks can export paths that would select the outer index again.
		env := slices.DeleteFunc(os.Environ(), func(variable string) bool {
			name, _, _ := strings.Cut(variable, "=")
			return name == "GIT_DIR" || name == "GIT_WORK_TREE" || name == "GIT_COMMON_DIR" || name == "GIT_INDEX_FILE"
		})
		fold, err = gitIgnoreCase(root, env)
		if err != nil {
			return false, err
		}
		if tracked, err := gitIndexTracks(root, key, fold, env); tracked || err != nil {
			return tracked, err
		}
	}
}

func gitIndexTracks(root, key string, fold bool, env []string) (bool, error) {
	// ls-files pathspec matching does not inherit core.ignoreCase.
	magic := ":(literal)"
	if fold {
		magic = ":(literal,icase)"
	}
	cmd := exec.Command("git", "--no-literal-pathspecs", "ls-files", "--cached", "--", magic+key)
	cmd.Env = env
	return runTracked(root, cmd)
}

func gitRepository(cwd string) (Repository, error) {
	probe := exec.Command("git", "rev-parse", "--show-toplevel")
	probe.Dir = cwd
	probe.Env = append(probe.Environ(), "LC_ALL=C")
	out, err := probe.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 128 && strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository (or any") {
			return Repository{}, nil
		}
		return Repository{}, fmt.Errorf("git rev-parse failed: %w", err)
	}
	root, err := filepath.EvalSymlinks(strings.TrimSuffix(string(out), "\n"))
	if err != nil {
		return Repository{}, err
	}
	common, err := runVCS(root, "git", "rev-parse", "--git-common-dir")
	if err != nil {
		return Repository{}, err
	}
	if !filepath.IsAbs(common) {
		common = root + "/" + common
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return Repository{}, err
	}
	uuid, err := GitRepositoryID(common, false)
	if err != nil {
		return Repository{}, err
	}
	repo := Repository{ID: "git", Root: root, GitCommon: common, GitUUID: uuid}
	remotes, err := runVCS(root, "git", "remote")
	if err != nil {
		return Repository{}, err
	}
	if slices.Contains(strings.Split(remotes, "\n"), "origin") {
		address, err := runVCS(root, "git", "remote", "get-url", "origin")
		if err != nil {
			return Repository{}, err
		}
		repo.ID, err = gitOrigin(address, root)
		if err != nil {
			return Repository{}, err
		}
	}
	return repo, nil
}

func hashKey(kind, value string) string {
	return fmt.Sprintf("git/%s/%x", kind, sha256.Sum256([]byte(value)))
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
			return "", errors.New("Unsupported Git remote helper. Configure a project plugin.")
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
		return "", errors.New("Unsupported Git origin scheme. Configure a project plugin.")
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
	// Both worktrees resolve relative origins from the primary worktree.
	list, err := runVCS(root, "git", "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return "", err
	}
	primary, _, _ := strings.Cut(list, "\x00")
	if !strings.HasPrefix(primary, "worktree ") {
		return "", errors.New("Cannot determine primary Git worktree.")
	}
	if !filepath.IsAbs(path) {
		path = primary[9:] + "/" + path
	}
	// Git traverses symlinks before "..". Cleaning first can associate
	// a different repository with the same shared files.
	resolved, err := filesystem.Canonical(path)
	if err == nil {
		path = resolved
	} else if !os.IsNotExist(err) {
		return "", err
	}
	return hashKey("local", path), nil
}

func runVCS(dir, program string, args ...string) (string, error) {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	// Keep credentials embedded in remote URLs out of error reports.
	if err != nil {
		return "", fmt.Errorf("%s %s failed: %w", program, args[0], err)
	}
	// Only the final LF is Git's delimiter. Local paths may end in CR or LF.
	return strings.TrimSuffix(string(out), "\n"), nil
}
