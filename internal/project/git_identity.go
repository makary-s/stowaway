package project

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/sys/unix"
)

func (c *Config) GitCommonDir() string {
	if c.provider.Name != "git" {
		return ""
	}
	return c.repository.GitCommon
}

// A glob expansion or dialog can outlive a remote change. Recheck Git
// under the writer lock before binding a new address to an existing project.
func (c *Config) RefreshGitIdentity() error {
	if c.provider.Name != "git" {
		return nil
	}
	repo, err := gitRepository(c.Root)
	if err != nil {
		return err
	}
	if repo.Root != c.Root || !c.SameRepository(&Config{repository: repo}) {
		return errors.New("Git repository changed. Retry the command.")
	}
	c.repository = repo
	return nil
}

// GitIdentity returns the clone UUID and the legacy storage keys derived
// from origin and the common directory. Only Git participates in this index.
func (c *Config) GitIdentity(create bool) (uuid, origin, common string, err error) {
	if c.provider.Name != "git" {
		return "", "", "", nil
	}
	repo := &c.repository
	if !filepath.IsAbs(repo.GitCommon) {
		return "", "", "", errors.New("missing Git common directory")
	}
	common = projectComponent(hashKey("common", repo.GitCommon))
	if !strings.HasPrefix(repo.ID, "git/common/") {
		origin = projectComponent(repo.ID)
	}
	if create && repo.GitUUID == "" {
		repo.GitUUID, err = GitRepositoryID(repo.GitCommon, true)
	}
	return repo.GitUUID, origin, common, err
}

var gitUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// GitRepositoryID reads only the common config, ignoring included files,
// global configuration and worktree-specific overrides.
func GitRepositoryID(common string, create bool) (string, error) {
	if create {
		// Serialize the read and first write across worktrees and independent
		// Stowaway storage directories. Git locks only the write itself.
		dir, err := os.Open(common)
		if err != nil {
			return "", err
		}
		defer dir.Close()
		if err := unix.Flock(int(dir.Fd()), unix.LOCK_EX); err != nil {
			return "", fmt.Errorf("lock Git directory: %w", err)
		}
	}
	const key = "stowaway.id"
	config := filepath.Join(common, "config")
	out, err := exec.Command("git", "config", "--file", config, "--no-includes", "--get-all", key).Output()
	if err == nil {
		id := strings.ToLower(strings.TrimSuffix(string(out), "\n"))
		if !gitUUID.MatchString(id) {
			return "", errors.New("expected a single UUID in Git local config stowaway.id")
		}
		return id, nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return "", fmt.Errorf("read Git local config stowaway.id: %w", err)
	}
	if !create {
		return "", nil
	}
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	id := fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	if err := exec.Command("git", "config", "--file", config, key, id).Run(); err != nil {
		return "", fmt.Errorf("save Git local config stowaway.id: %w", err)
	}
	return id, nil
}
