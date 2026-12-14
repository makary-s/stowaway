package hook

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"stowaway/internal/project"
)

type context struct {
	Repository project.Repository
	Provider   string
	Stamp      string
	project.HookPaths
}

func boundary(dir, marker string) (string, error) {
	if marker == "" {
		return "", nil
	}
	if !filepath.IsLocal(marker) || filepath.Base(marker) != marker || marker == "." {
		return "", fmt.Errorf("invalid marker")
	}
	for {
		_, err := os.Lstat(filepath.Join(dir, marker))
		if err == nil {
			return dir, nil
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

func (c *context) lookup(cwd string, provider project.Provider) (project.Repository, bool, error) {
	a := provider.Hook
	root, err := boundary(cwd, a.Marker)
	if err != nil || (a.Marker != "" && root == "") {
		return project.Repository{}, false, err
	}

	stamp := ""
	if root != "" {
		if id := project.MarkerIdentity(filepath.Join(root, a.Marker)); id != "" {
			stamp = fmt.Sprintf("%x:%s", sha256.Sum256(provider.Manifest), id)
		}
	}
	if stamp != "" && c.Provider == provider.Name && c.Repository.Root == root {
		current := a.CacheStamp(root, c.HookPaths, stamp)
		if current != "" && current == c.Stamp {
			return c.Repository, true, nil
		}
	}
	repo, ok, err := provider.Resolve(cwd)
	if err != nil || !ok {
		return repo, ok, err
	}
	// A resolver can return a logical alias of the physical marker root.
	repo.Root, err = filepath.EvalSymlinks(repo.Root)
	if err != nil {
		return project.Repository{}, false, err
	}
	paths := a.Paths(repo.Root)
	*c = context{Repository: repo, Provider: provider.Name, HookPaths: paths, Stamp: a.CacheStamp(repo.Root, paths, stamp)}
	if strings.ContainsAny(c.Watch, "\r\n") {
		c.Watch = ""
	}
	return repo, true, nil
}
