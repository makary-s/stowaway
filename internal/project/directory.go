package project

import (
	"errors"
	"fmt"
	"os/exec"

	"stowaway/internal/filesystem"
)

// CheckDirectory verifies both forms of the working path before sharing a tree.
// Ignore rules alone cannot tell whether files were tracked before a rule changed.
func (c *Config) CheckDirectory(key string) error {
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
		return errors.New("Only fully ignored directories can be shared. Update the ignore rules or share individual ignored files.")
	}
	link, err := c.Ignored(key)
	if err != nil {
		return err
	}
	if !link {
		return errors.New("The directory is ignored, but its symlink would be visible to version control. Update the ignore rules to cover both.")
	}

	var cmd *exec.Cmd
	if c.git {
		cmd, err = gitTracked(key, c.fold)
		if err != nil {
			return err
		}
	} else {
		if len(c.tracked) == 0 {
			return errors.New("This plugin cannot check for tracked files. Update the plugin or share individual ignored files.")
		}
		program, err := pluginExecutable(c.pluginDir, c.tracked[0])
		if err != nil {
			return err
		}
		cmd = exec.Command(program, append(c.tracked[1:], key)...)
	}
	cmd.Dir = c.Root
	var tracked trackedOutput
	cmd.Stdout = &tracked
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("Cannot check for tracked files. Check your version control setup and retry: %w", err)
	}
	if tracked {
		return errors.New("Version control tracks this path or files inside it. Share individual ignored files instead.")
	}
	return nil
}

// Do not retain potentially large listings of tracked paths.
type trackedOutput bool

func (w *trackedOutput) Write(p []byte) (int, error) {
	*w = *w || len(p) > 0
	return len(p), nil
}
