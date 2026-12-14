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
	IgnoreFiles                     []string
	AutoShare                       []string
	Ignored                         func(string) (bool, error)
	newConfig, pluginDir            string
	tracked                         stringList
	rules                           yaml.Node
	git, fold                       bool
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
	pluginDir string
	tracked   stringList
	AutoShare struct {
		Enabled  bool
		Patterns stringList
	} `yaml:"auto_share"`
	Storage              struct{ Directory *string }
	Plugins              stringList
	EnableBuiltinPlugins *bool `yaml:"enableBuiltinPlugins"`
	Ignore               yaml.Node
}

type ignoreConfig struct {
	Files   stringList
	Command stringList
}

type Repository struct {
	ID   string `json:"id"`
	Root string `json:"root"`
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

// ConfigPath locates the user config without opening it or resolving a project.
func ConfigPath() (string, error) {
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".config")
	}
	return filepath.Abs(filepath.Join(dir, "stowaway", "stowaway.yaml"))
}

// Resolve identifies the project before any optional ignore commands run.
func Resolve(lookup Lookup) (*Config, error) {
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
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}
	repo, git, err := cfg.resolve(configDir, cwd, lookup)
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
	directory, err = filesystem.Canonical(directory)
	if err != nil {
		return nil, err
	}
	if root == "/" || directory == "/" || root == directory || strings.HasPrefix(root, directory+"/") || strings.HasPrefix(directory, root+"/") {
		return nil, errors.New("Working tree and storage must be separate trees. Set storage.directory to a path outside your working copies.")
	}
	var patterns []string
	if cfg.AutoShare.Enabled {
		patterns = cfg.AutoShare.Patterns
	}
	return &Config{newConfig: newConfig, AutoShare: patterns, Root: root, Scope: scope, Project: projectComponent(repo.ID), Directory: directory, rules: cfg.Ignore, pluginDir: cfg.pluginDir, git: git, tracked: cfg.tracked}, nil
}

func (c *Config) LoadRules() error {
	var ignore ignoreConfig
	if !c.rules.IsZero() {
		if err := c.rules.Decode(&ignore); err != nil {
			return err
		}
		if ignore.Files == nil && ignore.Command == nil {
			return errors.New("Choose exactly one of ignore.files and ignore.command.")
		}
	} else if c.git {
		ignore.Files = []string{".gitignore"}
	}
	if c.pluginDir != "" && len(ignore.Command) > 0 {
		path, err := pluginExecutable(c.pluginDir, ignore.Command[0])
		if err != nil {
			return err
		}
		ignore.Command[0] = path
	}
	if c.git {
		fold, err := gitIgnoreCase(c.Root)
		if err != nil {
			return err
		}
		c.fold = fold
	}
	ignored, err := selection.New(c.Root, ignore.Files, ignore.Command, c.fold)
	if err != nil {
		return err
	}
	c.IgnoreFiles, c.Ignored = ignore.Files, ignored
	return nil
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
