package app

import (
	"crypto/sha256"
	"encoding/json"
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

	"stowaway/internal/rules"
)

// YAML decoding into []string silently converts numbers and booleans.
// Preserve the resolver and ignore contracts even when a value looks like a path.
type stringList []string

func (list *stringList) UnmarshalYAML(node *yaml.Node) error {
	var values []any
	if err := node.Decode(&values); err != nil {
		return err
	}
	*list = make(stringList, len(values))
	for i, value := range values {
		item, ok := value.(string)
		if !ok || item == "" {
			return fmt.Errorf("line %d: expected a list of non-empty strings", node.Line)
		}
		(*list)[i] = item
	}
	return nil
}

type config struct {
	Storage              struct{ Directory *string }
	Project              *struct{ Resolver stringList }
	Preset               *string
	Plugins              stringList
	EnableBuiltinPlugins *bool `yaml:"enableBuiltinPlugins"`
	Ignore               yaml.Node
}

type plugin struct {
	Resolver stringList
	Ignore   yaml.Node
}

type ignoreConfig struct {
	Files   stringList
	Command stringList
}

type repository struct {
	ID   string `json:"id"`
	Root string `json:"root"`
}

func xdgDir(key, fallback string) string {
	if dir := os.Getenv(key); dir != "" {
		return dir
	}
	return fallback
}

func load(needRules bool) (*project, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	configDir := filepath.Join(xdgDir("XDG_CONFIG_HOME", filepath.Join(home, ".config")), "stowaway")
	configDir, err = filepath.Abs(configDir)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(configDir, "stowaway.yaml"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var cfg config
	if len(strings.TrimSpace(string(data))) > 0 {
		var parsed *config
		if err := yaml.Unmarshal(data, &parsed); err != nil {
			return nil, err
		}
		if parsed == nil {
			return nil, errors.New("Expected a YAML mapping.")
		}
		cfg = *parsed
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}
	repo, git, defaults, err := cfg.resolve(configDir, cwd, home)
	if err != nil {
		return nil, err
	}
	if validKey(repo.ID) != nil || !filepath.IsAbs(repo.Root) {
		return nil, errors.New("Invalid project id or current directory outside project root.")
	}
	root, err := filepath.EvalSymlinks(repo.Root)
	if err != nil {
		return nil, err
	}
	scope, err := filepath.Rel(root, cwd)
	if err != nil || !filepath.IsLocal(scope) {
		return nil, errors.New("Current directory outside project root.")
	}
	if scope == "." {
		scope = ""
	}
	directory := filepath.Join(xdgDir("XDG_DATA_HOME", filepath.Join(home, ".local", "share")), "stowaway")
	if cfg.Storage.Directory != nil {
		directory = *cfg.Storage.Directory
	}
	if strings.HasPrefix(directory, "~/") {
		directory = filepath.Join(home, directory[2:])
	}
	if !filepath.IsAbs(directory) {
		return nil, errors.New("Expected an absolute storage.directory.")
	}
	directory, err = canonical(directory)
	if err != nil {
		return nil, err
	}
	if root == "/" || directory == "/" || root == directory || strings.HasPrefix(root, directory+"/") || strings.HasPrefix(directory, root+"/") {
		return nil, errors.New("Working tree and storage must be separate trees.")
	}
	var ignore ignoreConfig
	if needRules {
		if !cfg.Ignore.IsZero() {
			if err := cfg.Ignore.Decode(&ignore); err != nil {
				return nil, err
			}
			if ignore.Files == nil && ignore.Command == nil {
				return nil, errors.New("Choose exactly one of ignore.files and ignore.command.")
			}
		} else if defaults != "" {
			ignore.Files = []string{defaults}
		}
	}
	ignored, err := rules.New(root, ignore.Files, ignore.Command, git)
	if err != nil {
		return nil, err
	}
	p := &project{root: root, scope: scope, project: projectComponent(repo.ID), directory: directory, meta: filepath.Join(directory, ".stowaway"), ignored: ignored}
	if err := p.reload(); err != nil {
		return nil, err
	}
	return p, nil
}

func (c *config) resolve(dir, cwd, home string) (repository, bool, string, error) {
	explicit := c.Plugins != nil || c.EnableBuiltinPlugins != nil
	if explicit && (c.Project != nil || c.Preset != nil) {
		return repository{}, false, "", errors.New("Choose plugins or a legacy resolver configuration.")
	}
	if c.Project != nil {
		if c.Preset != nil {
			return repository{}, false, "", errors.New("Choose either preset or project.resolver.")
		}
		r, _, err := runResolver(c.Project.Resolver, dir, cwd, home, "project.resolver", false)
		return r, false, "", err
	}
	if c.Preset != nil {
		switch *c.Preset {
		case "arc":
			r, err := legacyArc(cwd)
			return r, false, ".arcignore", err
		case "git":
		default:
			return repository{}, false, "", errors.New("Expected preset: git or arc.")
		}
	} else if !explicit && (os.Getenv("STOWAWAY_PROJECT_ID") != "" || os.Getenv("STOWAWAY_PROJECT_ROOT") != "") {
		root := os.Getenv("STOWAWAY_PROJECT_ROOT")
		if root == "" {
			root = cwd
		}
		root, err := filepath.Abs(root)
		if err != nil {
			return repository{}, false, "", err
		}
		root, err = filepath.EvalSymlinks(root)
		if err != nil {
			return repository{}, false, "", err
		}
		id := os.Getenv("STOWAWAY_PROJECT_ID")
		if id == "" {
			id = strings.TrimPrefix(root, "/")
		}
		return repository{id, root}, false, ".gitignore", nil
	}
	for _, name := range c.Plugins {
		if validKey(name) != nil || strings.Contains(name, "/") {
			return repository{}, false, "", errors.New("plugins must be a list of plugin names.")
		}
	}
	plugins := filepath.Join(dir, "plugins")
	for _, name := range c.Plugins {
		data, err := os.ReadFile(filepath.Join(plugins, name+".yaml"))
		if err != nil {
			return repository{}, false, "", err
		}
		var item plugin
		if err := yaml.Unmarshal(data, &item); err != nil {
			return repository{}, false, "", err
		}
		repo, matched, err := runResolver(item.Resolver, plugins, cwd, home, name+".resolver", true)
		if err != nil {
			return repository{}, false, "", err
		}
		if matched {
			c.Ignore = item.Ignore
			return repo, false, "", nil
		}
	}
	if c.EnableBuiltinPlugins == nil || *c.EnableBuiltinPlugins {
		repo, err := gitRepository(cwd)
		if err != nil || repo.Root != "" {
			return repo, true, ".gitignore", err
		}
	}
	return repository{}, false, "", errors.New("No enabled plugin recognized this directory.")
}

func runResolver(argv []string, dir, cwd, home, label string, allowDecline bool) (repository, bool, error) {
	if len(argv) == 0 || slices.Contains(argv, "") {
		return repository{}, false, fmt.Errorf("%s requires a nonempty list of strings", label)
	}
	executable := argv[0]
	if strings.HasPrefix(executable, "~/") {
		executable = filepath.Join(home, executable[2:])
	} else if !filepath.IsAbs(executable) && strings.Contains(executable, "/") {
		executable = filepath.Join(dir, executable)
	}
	cmd := exec.Command(executable, append(argv[1:], cwd)...)
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if allowDecline && errors.As(err, &exit) && exit.ExitCode() == 1 {
			return repository{}, false, nil
		}
		return repository{}, false, fmt.Errorf("%s failed: %w", label, err)
	}
	var repo repository
	if json.Unmarshal(out, &repo) != nil || repo.ID == "" || !filepath.IsAbs(repo.Root) {
		return repository{}, false, fmt.Errorf("%s must return {id, root} with an absolute root.", label)
	}
	return repo, true, nil
}

func runVCS(dir, program string, args ...string) (string, error) {
	cmd := exec.Command(program, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	// Keep credentials embedded in remote URLs out of error reports.
	if err != nil {
		return "", fmt.Errorf("%s %s failed: %w", program, args[0], err)
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

func legacyArc(cwd string) (repository, error) {
	root, err := runVCS(cwd, "arc", "root")
	if err != nil {
		return repository{}, err
	}
	raw, err := runVCS(cwd, "arc", "info", "--json", "--mount")
	if err != nil {
		return repository{}, err
	}
	var info struct{ Repository string }
	if json.Unmarshal([]byte(raw), &info) != nil || info.Repository == "" || !filepath.IsAbs(root) {
		return repository{}, errors.New("Expected repository name and absolute mount root from Arc.")
	}
	return repository{info.Repository, root}, nil
}

func gitRepository(cwd string) (repository, error) {
	probe := exec.Command("git", "rev-parse", "--show-toplevel")
	probe.Dir = cwd
	probe.Env = append(probe.Environ(), "LC_ALL=C")
	out, err := probe.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 128 && strings.HasPrefix(string(exit.Stderr), "fatal: not a git repository (or any") {
			return repository{}, nil
		}
		return repository{}, fmt.Errorf("git rev-parse failed: %w", err)
	}
	root, err := filepath.EvalSymlinks(strings.TrimRight(string(out), "\r\n"))
	if err != nil {
		return repository{}, err
	}
	remotes, err := runVCS(root, "git", "remote")
	if err != nil {
		return repository{}, err
	}
	if slices.Contains(strings.Split(remotes, "\n"), "origin") {
		address, err := runVCS(root, "git", "remote", "get-url", "origin")
		if err != nil {
			return repository{}, err
		}
		id, err := gitOrigin(address, root)
		return repository{id, root}, err
	}
	common, err := runVCS(root, "git", "rev-parse", "--git-common-dir")
	if err != nil {
		return repository{}, err
	}
	if !filepath.IsAbs(common) {
		common = filepath.Join(root, common)
	}
	common, err = filepath.EvalSymlinks(common)
	if err != nil {
		return repository{}, err
	}
	return repository{hashKey("common", common), root}, nil
}

func hashKey(kind, value string) string {
	return fmt.Sprintf("git/%s/%x", kind, sha256.Sum256([]byte(value)))
}

var scpOrigin = regexp.MustCompile(`^(?:[^@/]+@)?(\[[^\]]+\]|[^/:]+):(.+)$`)

func gitOrigin(address, root string) (string, error) {
	if !strings.Contains(address, "://") {
		if strings.Contains(address, "::") {
			return "", errors.New("Unsupported Git remote helper. Configure project.resolver.")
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
		return "", errors.New("Unsupported Git origin scheme. Configure project.resolver.")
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
