package project

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Provider describes one candidate in resolver order. Only the matching
// provider supplies settings and commands for a working copy.
type Provider struct {
	Name      string
	Manifest  []byte
	Resolve   func(cwd string) (Repository, bool, error)
	Hook      Hook
	vcsName   string
	protected []string
	ignore    func(root string) (ignoreConfig, error)
	tracked   func(root, key string, fold bool) (bool, error)
}

type Lookup func(cwd string, provider Provider) (Repository, bool, error)

func externalProvider(dir string, m manifest, data []byte) Provider {
	return Provider{
		Name: m.Name, Manifest: data, vcsName: m.VCSName, protected: m.Protected,
		Resolve: func(cwd string) (Repository, bool, error) {
			return runResolver(m.Resolver, dir, cwd, m.Name+".resolver")
		},
		Hook: externalHook(m.Hook.Marker, m.Hook.Watch),
		ignore: func(_ string) (ignoreConfig, error) {
			rules, err := decodeRules(m.Ignore)
			if err == nil && len(rules.Command) > 0 {
				rules.Command[0], err = pluginExecutable(dir, rules.Command[0])
			}
			return rules, err
		},
		tracked: func(root, key string, _ bool) (bool, error) {
			program, err := pluginExecutable(dir, m.Tracked[0])
			if err != nil {
				return false, err
			}
			return runTracked(root, exec.Command(program, append(m.Tracked[1:], key)...))
		},
	}
}

func decodeRules(node yaml.Node) (ignoreConfig, error) {
	var rules ignoreConfig
	if !node.IsZero() {
		if err := node.Decode(&rules); err != nil {
			return rules, err
		}
		if rules.Files == nil && rules.Command == nil {
			return rules, errors.New("Choose exactly one of ignore.files and ignore.command.")
		}
	}
	if rules.GlobalFiles != nil && rules.Files == nil {
		return rules, errors.New("ignore.globalFiles requires ignore.files")
	}
	for i, path := range rules.GlobalFiles {
		if strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return rules, err
			}
			path = filepath.Join(home, path[2:])
		}
		if !filepath.IsAbs(path) || strings.ContainsRune(path, 0) {
			return rules, fmt.Errorf("expected an absolute or ~/ path in ignore.globalFiles: %q", path)
		}
		rules.GlobalFiles[i] = path
	}
	return rules, nil
}
