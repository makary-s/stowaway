package integrations

import (
	"fmt"
	"os"
	"path/filepath"

	"stowaway/internal/filesystem"
	"stowaway/internal/project"
)

// Only the fact that the question was settled matters. Installed state
// always comes from the integration itself, including after manual removal.
func answerPath(name string, dryRun bool) (string, error) {
	config, err := project.ConfigPath()
	if err != nil {
		return "", err
	}
	if name == "git.worktree" {
		common, err := gitCommonDir()
		if err != nil {
			return "", err
		}
		id, err := project.GitRepositoryID(common, !dryRun)
		if err != nil || id == "" {
			return "", err
		}
		name += "-" + id
	}
	return filepath.Join(filepath.Dir(config), "answered", name), nil
}

func answered(name string, dryRun bool) (bool, error) {
	path, err := answerPath(name, dryRun)
	if err != nil || path == "" {
		return false, err
	}
	err = filesystem.RequireFile(path)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

func remember(name string) error {
	path, err := answerPath(name, false)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return filesystem.RequireFile(path)
	}
	if err != nil {
		return fmt.Errorf("could not save the decision for %s: %w", name, err)
	}
	return f.Close()
}
