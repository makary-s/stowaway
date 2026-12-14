package project

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"stowaway/internal/filesystem"
)

type manifest struct {
	Name      string
	VCSName   string `yaml:"vcsName"`
	Resolver  stringList
	Tracked   stringList
	Protected stringList
	Ignore    yaml.Node
	Hook      struct{ Marker, Watch string }
}

var pluginName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

func validPluginName(name string) bool {
	return pluginName.MatchString(name) && !strings.EqualFold(name, "git")
}

func readManifest(dir, expected string) (manifest, []byte, error) {
	var m manifest
	path := filepath.Join(dir, "plugin.yaml")
	if err := filesystem.RequireFile(path); err != nil {
		return m, nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return m, nil, err
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&m); err != nil {
		return m, nil, fmt.Errorf("%s: %w", path, err)
	}
	if !validPluginName(m.Name) || expected != "" && m.Name != expected {
		return m, nil, fmt.Errorf("invalid or mismatched plugin name %q in %s", m.Name, path)
	}
	if strings.TrimSpace(m.VCSName) != m.VCSName || strings.IndexFunc(m.VCSName, unicode.IsControl) >= 0 {
		return m, nil, fmt.Errorf("invalid vcsName in %s", path)
	}
	for _, name := range m.Protected {
		if filesystem.ValidKey(name) != nil || strings.ContainsAny(name, "/\\*?[]{}") || strings.IndexFunc(name, unicode.IsControl) >= 0 {
			return m, nil, fmt.Errorf("invalid protected name %q in %s. Use a single literal name", name, path)
		}
	}
	if len(m.Resolver) == 0 || slices.Contains(m.Resolver, "") {
		return m, nil, fmt.Errorf("expected a resolver command in %s", path)
	}
	if m.Tracked != nil && len(m.Tracked) == 0 {
		return m, nil, fmt.Errorf("expected a tracked command in %s", path)
	}
	return m, data, nil
}

// Check commands without running code from a plugin during installation.
func validatePlugin(dir, name string) error {
	m, _, err := readManifest(dir, name)
	if err != nil {
		return err
	}
	if m.Hook.Marker != "" && (filesystem.ValidKey(m.Hook.Marker) != nil || strings.Contains(m.Hook.Marker, "/")) ||
		m.Hook.Watch != "" && filesystem.ValidKey(m.Hook.Watch) != nil {
		return fmt.Errorf("invalid hook marker or watch path in plugin.yaml")
	}
	if err := checkExecutable(dir, m.Resolver[0]); err != nil {
		return err
	}
	if len(m.Tracked) > 0 {
		if err := checkExecutable(dir, m.Tracked[0]); err != nil {
			return err
		}
	}
	if !m.Ignore.IsZero() {
		var rules ignoreConfig
		if err := m.Ignore.Decode(&rules); err != nil {
			return err
		}
		if (rules.Files == nil) == (rules.Command == nil) || len(rules.Files)+len(rules.Command) == 0 {
			return fmt.Errorf("choose either ignore.files or ignore.command in plugin.yaml")
		}
		for _, file := range rules.Files {
			if filesystem.ValidKey(file) != nil || strings.Contains(file, "/") {
				return fmt.Errorf("invalid ignore filename %q", file)
			}
		}
		if len(rules.Command) > 0 {
			return checkExecutable(dir, rules.Command[0])
		}
	}
	return nil
}

func pluginExecutable(dir, command string) (string, error) {
	path := command
	if strings.HasPrefix(command, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		path = filepath.Join(home, command[2:])
	} else if strings.Contains(command, "/") && !filepath.IsAbs(command) {
		if !filepath.IsLocal(command) {
			return "", fmt.Errorf("plugin command %q must stay inside the plugin directory", command)
		}
		path = filepath.Join(dir, command)
	}
	return path, nil
}

func checkExecutable(dir, command string) error {
	path, err := pluginExecutable(dir, command)
	if err != nil {
		return err
	}
	if _, err := exec.LookPath(path); err != nil {
		return fmt.Errorf("cannot run %q. Check that the file exists and is executable: %w", command, err)
	}
	return nil
}
