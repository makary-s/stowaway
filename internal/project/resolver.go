package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"stowaway/internal/filesystem"
)

// A Provider resolves a single candidate in the configured plugin order.
type Provider struct {
	Name     string
	Manifest []byte
	Builtin  bool
	Resolve  func() (Repository, bool, error)
}

type Lookup func(cwd string, provider Provider) (Repository, bool, error)

var ErrOutside = errors.New("Couldn't find a project here. Run inside a Git working copy.\n  Using another version control system? Check the plugins in stowaway.yaml.")

func (c *config) resolve(dir, cwd, home string, lookup Lookup) (Repository, bool, error) {
	if lookup == nil {
		lookup = func(_ string, p Provider) (Repository, bool, error) {
			return p.Resolve()
		}
	}
	for _, name := range c.Plugins {
		if filesystem.ValidKey(name) != nil || strings.Contains(name, "/") {
			return Repository{}, false, errors.New("plugins must be a list of plugin names.")
		}
	}
	plugins := filepath.Join(dir, "plugins")
	for _, name := range c.Plugins {
		data, err := os.ReadFile(filepath.Join(plugins, name+".yaml"))
		if err != nil {
			return Repository{}, false, err
		}
		var item plugin
		if err := yaml.Unmarshal(data, &item); err != nil {
			return Repository{}, false, err
		}
		repo, matched, err := lookup(cwd, Provider{Name: name, Manifest: data, Resolve: func() (Repository, bool, error) {
			return runResolver(item.Resolver, plugins, cwd, home, name+".resolver")
		}})
		if err != nil {
			return Repository{}, false, err
		}
		if matched {
			c.Ignore = item.Ignore
			return repo, false, nil
		}
	}
	if c.EnableBuiltinPlugins == nil || *c.EnableBuiltinPlugins {
		repo, matched, err := lookup(cwd, Provider{Name: "git", Builtin: true, Resolve: func() (Repository, bool, error) {
			r, err := gitRepository(cwd)
			return r, r.Root != "", err
		}})
		if err != nil || matched {
			return repo, true, err
		}
	}
	return Repository{}, false, ErrOutside
}

func runResolver(argv []string, dir, cwd, home, label string) (Repository, bool, error) {
	if len(argv) == 0 || slices.Contains(argv, "") {
		return Repository{}, false, fmt.Errorf("%s requires a nonempty list of strings", label)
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
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return Repository{}, false, nil
		}
		return Repository{}, false, fmt.Errorf("%s failed: %w", label, err)
	}
	var repo Repository
	if json.Unmarshal(out, &repo) != nil || repo.ID == "" || !filepath.IsAbs(repo.Root) {
		return Repository{}, false, fmt.Errorf("%s must return {id, root} with an absolute root.", label)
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
