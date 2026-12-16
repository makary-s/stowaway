package project

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"go.yaml.in/yaml/v3"

	"stowaway/internal/filesystem"
	"stowaway/internal/selection"
)

type Config struct {
	Root, Scope, Project, Directory string
	VCSName                         string
	IgnoreFiles                     []string
	DefaultLinks                    []string
	Ignored                         func(string) (bool, error)
	rules                           selection.Rules
	Paths                           filesystem.PathPolicy
	newConfig                       string
	provider                        Provider
	repository                      Repository
	fold                            bool
}

// A first installation can assign a UUID while init is prompting.
func (c *Config) SameRepository(next *Config) bool {
	a, b := c.repository, next.repository
	return a.ID == b.ID && a.GitCommon == b.GitCommon && (a.GitUUID == "" || a.GitUUID == b.GitUUID)
}

func (c *Config) PluginName() string { return c.provider.Name }

func (c *Config) DisplayID() string {
	if c.PluginName() != "git" {
		return c.repository.ID
	}
	id := strings.TrimPrefix(c.Project, "git%2Fproject%2F")
	return "git/project/" + id[:min(len(id), 12)]
}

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
	DefaultLinks         stringList `yaml:"default_links"`
	Storage              struct{ Directory *string }
	Plugins              stringList
	EnableBuiltinPlugins *bool `yaml:"enableBuiltinPlugins"`
	Ignore               yaml.Node
}

type ignoreConfig struct {
	Files       stringList
	GlobalFiles stringList `yaml:"globalFiles"`
	Command     stringList
}

type Repository struct {
	ID         string `json:"id"`
	Root       string `json:"root"`
	IgnoreCase bool   `json:"ignoreCase,omitempty"`
	// The Bash session caches these alongside ID until Git's shared config changes.
	GitCommon string `json:"gitCommon,omitempty"`
	GitUUID   string `json:"gitUUID,omitempty"`
}

func xdgDir(key, fallback string) string {
	if dir := os.Getenv(key); dir != "" {
		return dir
	}
	return fallback
}

func Load(needRules bool) (*Config, error) {
	cfg, err := Resolve(nil)
	if err == nil && needRules {
		err = cfg.LoadRules()
	}
	return cfg, err
}

// Preserve parent traversals through symlinks, including a logical $PWD.
func absolutePath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return path, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return cwd + "/" + path, nil
}

// ConfigPath locates the user config without opening it or resolving a project.
func ConfigPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = home + "/.config"
	}
	dir, err := absolutePath(dir)
	if err != nil {
		return "", err
	}
	if strings.Contains(dir+"/", "/../") {
		dir, err = filesystem.Canonical(dir)
		if err != nil {
			return "", err
		}
	}
	return filepath.Join(dir, "stowaway", "stowaway.yaml"), nil
}

// Resolve identifies the project before any optional ignore commands run.
func Resolve(lookup Lookup) (*Config, error) {
	return resolve(lookup, "")
}

func resolve(lookup Lookup, source string) (*Config, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	configDir := filepath.Dir(path)
	data, err := os.ReadFile(path)
	var newConfig string
	if os.IsNotExist(err) {
		data = []byte(defaultConfig)
		newConfig = path
	} else if err != nil {
		return nil, err
	}
	cfg, err := parseConfig(data)
	if err != nil {
		return nil, err
	}
	if source != "" && !cfg.enabled(source) {
		return nil, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}
	repo, provider, err := cfg.resolve(configDir, cwd, lookup)
	if err != nil {
		return nil, err
	}
	if filesystem.ValidKey(repo.ID) != nil || !filepath.IsAbs(repo.Root) {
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
	directory := xdgDir("XDG_DATA_HOME", home+"/.local/share") + "/stowaway"
	if cfg.Storage.Directory != nil {
		directory = *cfg.Storage.Directory
	}
	if strings.HasPrefix(directory, "~/") {
		directory = home + directory[1:]
	}
	if !filepath.IsAbs(directory) {
		return nil, errors.New("Expected an absolute storage.directory.")
	}
	directory, err = filesystem.Canonical(directory)
	if err != nil {
		return nil, err
	}
	if root == "/" || directory == "/" || root == directory || strings.HasPrefix(root, directory+"/") || strings.HasPrefix(directory, root+"/") {
		return nil, errors.New("Working tree and storage must be separate trees. Set storage.directory to a path outside your working copies.")
	}
	vcsName := provider.vcsName
	if vcsName == "" {
		vcsName = "version control"
	}
	return &Config{
		newConfig: newConfig, DefaultLinks: cfg.DefaultLinks, Root: root, Scope: scope,
		Project: projectComponent(repo.ID), Directory: directory,
		provider: provider, repository: repo, VCSName: vcsName, fold: repo.IgnoreCase, Paths: provider.protected,
	}, nil
}

func (c *Config) LoadRules() error {
	return c.loadRules(false)
}

func (c *Config) loadRules(automatic bool) error {
	ignore, err := c.provider.ignore(c.Root)
	if err != nil {
		return err
	}
	if automatic && c.provider.Name == "git" && len(ignore.Command) != 0 {
		// A user-configured command can run a script supplied by the new checkout.
		return errors.New("automatic restore skipped because Git uses ignore.command. Review it before running stowaway")
	}
	options := selection.IgnoreOptions{IgnoreCase: c.fold, MatchBytes: c.provider.Name == "git"}
	ignored, err := selection.New(c.Root, ignore.Files, ignore.GlobalFiles, ignore.Command, options)
	if err != nil {
		return err
	}
	c.IgnoreFiles, c.Ignored, c.rules = ignore.Files, ignored.Ignored, ignored
	return nil
}

// PreviewAfterPrune is for descendants of a verified broken link only.
// No local rules or nested repositories can remain below the removed link.
// Recheck the entire subtree against the enclosing indexes.
func (c Config) PreviewAfterPrune(parent string) *Config {
	c.Ignored = func(key string) (bool, error) { return c.rules(key, parent) }
	tracked := c.provider.tracked
	c.provider.tracked = func(root, key string, fold bool) (bool, error) {
		if strings.HasPrefix(key, parent+"/") {
			key = parent
		}
		return tracked(root, key, fold)
	}
	return &c
}

// Encode the ID as one path component and preserve case on case-insensitive volumes.
func projectComponent(id string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

func parseConfig(data []byte) (config, error) {
	var cfg config
	if len(strings.TrimSpace(string(data))) > 0 {
		var parsed *config
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&parsed); err != nil {
			return cfg, err
		}
		if parsed == nil {
			return cfg, errors.New("Expected a YAML mapping.")
		}
		cfg = *parsed
	}
	seen := map[string]bool{}
	for _, name := range cfg.Plugins {
		if !validPluginName(name) || seen[name] {
			return cfg, fmt.Errorf("invalid or duplicate plugin name %q in stowaway.yaml", name)
		}
		seen[name] = true
	}
	return cfg, nil
}
