package project

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"stowaway/internal/filesystem"
)

// Tracked checks the path and its descendants, including entries missing on disk.
func (c *Config) Tracked(key string) (bool, error) {
	if err := filesystem.ValidKey(key); err != nil {
		return false, err
	}
	if err := c.Paths.Check(key); err != nil {
		return false, err
	}
	tracked, err := c.provider.tracked(c.Root, key, c.fold)
	if err != nil {
		return false, fmt.Errorf("Could not check whether this path is tracked by %s. Check your setup and retry: %w", c.VCSName, err)
	}
	return tracked, nil
}

type trackedError string

func (e trackedError) Error() string { return string(e) }

func IsTracked(err error) bool {
	_, ok := errors.AsType[trackedError](err)
	return ok
}

func (c *Config) CheckFile(key string) error {
	if err := c.CheckFileUntracked(key); err != nil {
		return err
	}
	// Local rules must stay readable without following checkout symlinks.
	base := filepath.Base(key)
	for _, name := range c.IgnoreFiles {
		if base == name || c.fold && strings.EqualFold(base, name) {
			return fmt.Errorf("Cannot link %s. Local ignore files must remain ordinary files.", key)
		}
	}
	return nil
}

func (c *Config) CheckFileUntracked(key string) error {
	return c.checkUntracked(key, false)
}

func (c *Config) checkUntracked(key string, directory bool) error {
	tracked, err := c.Tracked(key)
	if err != nil || !tracked {
		return err
	}
	if directory {
		return trackedError("This folder or its contents are tracked by " + c.VCSName + ". Share individual ignored, untracked files instead.")
	}
	return trackedError("This path is tracked by " + c.VCSName + ". Choose an ignored, untracked file instead.")
}

func runTracked(root string, cmd *exec.Cmd) (bool, error) {
	cmd.Dir = root
	var tracked trackedOutput
	cmd.Stdout = &tracked
	if err := cmd.Run(); err != nil {
		return false, err
	}
	return bool(tracked), nil
}

// Do not retain potentially large listings of tracked paths.
type trackedOutput bool

func (w *trackedOutput) Write(p []byte) (int, error) {
	*w = *w || len(p) > 0
	return len(p), nil
}
