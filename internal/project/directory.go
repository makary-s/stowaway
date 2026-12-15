package project

import (
	"errors"

	"stowaway/internal/filesystem"
)

var ErrDirectoryNotIgnored = errors.New("The directory is not ignored. Update the ignore rules or use --force once for an untracked directory.")

var ErrLinkNotIgnored = errors.New("The directory is ignored, but its symlink would be visible to version control. Remove the trailing / in the ignore rule or use --force once.")

// CheckDirectory verifies both forms of the working path before sharing a tree.
// Ignore rules alone cannot tell whether files were tracked before a rule changed.
func (c *Config) CheckDirectory(key string) error {
	if err := c.CheckDirectoryIgnore(key); err != nil {
		return err
	}
	return c.CheckDirectoryUntracked(key)
}

func (c *Config) CheckDirectoryUntracked(key string) error {
	return c.checkUntracked(key, true)
}

func (c *Config) CheckDirectoryIgnore(key string) error {
	if err := filesystem.ValidKey(key); err != nil {
		return err
	}
	if c.Ignored == nil {
		return errors.New("Cannot verify directory ignore rules. Check the project configuration.")
	}
	dir, err := c.Ignored(key + "/")
	if err != nil {
		return err
	}
	if !dir {
		return ErrDirectoryNotIgnored
	}
	link, err := c.Ignored(key)
	if err != nil {
		return err
	}
	if !link {
		return ErrLinkNotIgnored
	}

	return nil
}
