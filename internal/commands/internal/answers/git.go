package answers

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"

	"stowaway/internal/filesystem"
	"stowaway/internal/project"
)

func GitAnswerPath(common, uuid string) (string, error) {
	config, err := project.ConfigPath()
	if err != nil {
		return "", err
	}
	if uuid == "" {
		uuid = fmt.Sprintf("%x", sha256.Sum256([]byte(common)))
	}
	return filepath.Join(filepath.Dir(config), "answered", "git.worktree-"+uuid), nil
}

// MigrateGitAnswer consumes a path-based decision once. A later clone at
// the same path must not inherit the previous repository's answer.
func MigrateGitAnswer(common, uuid string) error {
	if common == "" || uuid == "" {
		return nil
	}
	legacy, err := GitAnswerPath(common, "")
	if err != nil {
		return err
	}
	if err := filesystem.RequireFile(legacy); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	path, err := GitAnswerPath(common, uuid)
	if err != nil {
		return err
	}
	if err := os.Link(legacy, path); err != nil && !os.IsExist(err) && !os.IsNotExist(err) {
		return err
	}
	if err := filesystem.RequireFile(path); err != nil {
		return err
	}
	if err := os.Remove(legacy); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
