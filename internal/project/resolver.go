package project

import (
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
)

var ErrOutside = errors.New("Couldn't find a project here. Run inside a Git working copy.\n  Using another version control system? Check the plugins in stowaway.yaml.")

func (c *config) resolve(dir, cwd string, lookup Lookup) (Repository, Provider, error) {
	if lookup == nil {
		lookup = func(cwd string, p Provider) (Repository, bool, error) {
			return p.Resolve(cwd)
		}
	}
	for _, name := range c.Plugins {
		folder := filepath.Join(dir, "plugins", name)
		item, data, err := readManifest(folder, name)
		if err != nil {
			return Repository{}, Provider{}, fmt.Errorf("cannot load plugin %q: %w. Check stowaway plugin or run stowaway plugin disable %s", name, err, name)
		}
		provider := externalProvider(folder, item, data)
		repo, matched, err := lookup(cwd, provider)
		if err != nil || matched {
			return repo, provider, err
		}
	}
	if c.EnableBuiltinPlugins == nil || *c.EnableBuiltinPlugins {
		provider := gitProvider(c.Ignore)
		repo, matched, err := lookup(cwd, provider)
		if err != nil || matched {
			return repo, provider, err
		}
	}
	return Repository{}, Provider{}, ErrOutside
}

func runResolver(argv []string, dir, cwd, label string) (Repository, bool, error) {
	if len(argv) == 0 || slices.Contains(argv, "") {
		return Repository{}, false, fmt.Errorf("%s requires a nonempty list of strings", label)
	}
	executable, err := pluginExecutable(dir, argv[0])
	if err != nil {
		return Repository{}, false, err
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
