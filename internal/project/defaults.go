package project

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
)

//go:embed defaults.yaml
var defaultConfig string

// DefaultYAML returns the exact template used on first run.
func DefaultYAML() string { return defaultConfig }

// EnsureConfig publishes the exact defaults used during project resolution.
// A concurrent config must never be overwritten or silently ignored.
func (c *Config) EnsureConfig() error {
	if c.newConfig == "" {
		return nil
	}
	dir := filepath.Dir(c.newConfig)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".stowaway-*.yaml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, writeErr := f.WriteString(defaultConfig)
	if err := f.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	if err := os.Link(f.Name(), c.newConfig); err != nil {
		return fmt.Errorf("cannot create %s. Check the config and retry: %w", c.newConfig, err)
	}
	c.newConfig = ""
	return nil
}
