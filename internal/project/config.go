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
	Ignored                         func(string) (bool, error)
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
	Storage              struct{ Directory *string }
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

func Load(needRules bool) (*Config, error) {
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
		decoder := yaml.NewDecoder(bytes.NewReader(data))
		decoder.KnownFields(true)
		if err := decoder.Decode(&parsed); err != nil {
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
	repo, git, err := cfg.resolve(configDir, cwd, home)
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
	var ignore ignoreConfig
	if needRules {
		if !cfg.Ignore.IsZero() {
			if err := cfg.Ignore.Decode(&ignore); err != nil {
				return nil, err
			}
			if ignore.Files == nil && ignore.Command == nil {
				return nil, errors.New("Choose exactly one of ignore.files and ignore.command.")
			}
		} else if git {
			ignore.Files = []string{".gitignore"}
		}
	}
	ignored, err := selection.New(root, ignore.Files, ignore.Command, git)
	if err != nil {
		return nil, err
	}
	return &Config{Root: root, Scope: scope, Project: projectComponent(repo.ID), Directory: directory, IgnoreFiles: ignore.Files, Ignored: ignored}, nil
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
