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
)

func gitIgnoreCase(root string) (bool, error) {
	cmd := exec.Command("git", "config", "--type=bool", "--get", "core.ignoreCase")
	cmd.Dir = root
	out, err := cmd.Output()
	var exit *exec.ExitError
	if err != nil && !(errors.As(err, &exit) && exit.ExitCode() == 1) {
		return false, fmt.Errorf("read Git core.ignoreCase: %w", err)
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func gitTracked(key string, fold bool) (*exec.Cmd, error) {
	for part := range strings.SplitSeq(key, "/") {
		if strings.EqualFold(part, ".git") {
			return nil, errors.New("Cannot share a version control directory.")
		}
	}
	// ls-files pathspec matching does not inherit core.ignoreCase.
	magic := ":(literal)"
	if fold {
		magic = ":(literal,icase)"
	}
	return exec.Command("git", "--no-literal-pathspecs", "ls-files", "--cached", "--", magic+key), nil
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
	root, err := filepath.EvalSymlinks(strings.TrimRight(string(out), "\r\n"))
	if err != nil {
		return Repository{}, err
	}
	remotes, err := runVCS(root, "git", "remote")
	if err != nil {
		return Repository{}, err
	}
	if slices.Contains(strings.Split(remotes, "\n"), "origin") {
		address, err := runVCS(root, "git", "remote", "get-url", "origin")
		if err != nil {
			return Repository{}, err
		}
		id, err := gitOrigin(address, root)
		return Repository{id, root}, err
	}
	common, err := runVCS(root, "git", "rev-parse", "--git-common-dir")
	if err != nil {
		return Repository{}, err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return Repository{}, err
	}
	return Repository{hashKey("common", common), root}, nil
}

func hashKey(kind, value string) string {
	return fmt.Sprintf("git/%s/%x", kind, sha256.Sum256([]byte(value)))
}

var scpOrigin = regexp.MustCompile(`^(?:[^@/]+@)?(\[[^\]]+\]|[^/:]+):(.+)$`)

func gitOrigin(address, root string) (string, error) {
	if !strings.Contains(address, "://") {
		if strings.Contains(address, "::") {
			return "", errors.New("Unsupported Git remote helper. Configure a project plugin.")
		}
		if m := scpOrigin.FindStringSubmatch(address); m != nil {
			service := ""
			if strings.HasPrefix(m[2], "/") {
				service = "scp-absolute/"
			}
			return networkOrigin(m[1], m[2], service)
		}
		return localOrigin(address, root)
	}
	u, err := url.Parse(address)
	if err != nil {
		return "", errors.New("Invalid Git origin URL.")
	}
	if u.Scheme == "file" {
		if (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || !filepath.IsAbs(u.Path) || strings.Contains(strings.ToLower(u.EscapedPath()), "%2f") {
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
		service = u.Scheme + ":" + port + "/"
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return networkOrigin(host, u.EscapedPath(), service)
}

func networkOrigin(host, path, service string) (string, error) {
	repo := strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if host == "" || repo == "" {
		return "", errors.New("Expected Git origin host and repository.")
	}
	return hashKey("origin", service+strings.ToLower(host)+"/"+repo), nil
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
		path = filepath.Join(primary[9:], path)
	}
	path = filepath.Clean(path)
	if _, err := os.Stat(path); err == nil {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return "", err
		}
	}
	return hashKey("local", path), nil
}
