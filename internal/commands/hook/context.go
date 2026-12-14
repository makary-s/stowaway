package hook

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"go.yaml.in/yaml/v3"

	"stowaway/internal/project"
)

// A marker is a promise by a plugin that its root identifies a worktree.
// Plugins without one still participate in the normal resolver chain.
type adapter struct {
	Marker string
	Watch  string
}

type context struct {
	Repository project.Repository
	Provider   string
	Stamp      string
	Watch      string
	Common     string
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

func identity(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	stat := info.Sys().(*syscall.Stat_t)
	return fmt.Sprintf("%d:%d", stat.Dev, stat.Ino)
}

func (c *context) lookup(cwd string, provider project.Provider) (project.Repository, bool, error) {
	var config struct{ Hook adapter }
	if err := yaml.Unmarshal(provider.Manifest, &config); err != nil {
		return project.Repository{}, false, err
	}
	a := config.Hook
	if provider.Builtin {
		a = gitAdapter()
	}
	root, err := boundary(cwd, a.Marker)
	if err != nil || (a.Marker != "" && root == "") {
		return project.Repository{}, false, err
	}

	stamp := ""
	if root != "" {
		if id := identity(filepath.Join(root, a.Marker)); id != "" {
			stamp = fmt.Sprintf("%x:%s", sha256.Sum256(provider.Manifest), id)
		}
	}
	if stamp != "" && c.Provider == provider.Name && c.Repository.Root == root {
		current := stamp
		if provider.Builtin {
			current = c.gitStamp(stamp)
		}
		if current != "" && current == c.Stamp {
			return c.Repository, true, nil
		}
	}
	repo, ok, err := provider.Resolve()
	if err != nil || !ok {
		return repo, ok, err
	}
	// A resolver can return a logical alias of the physical marker root.
	repo.Root, err = filepath.EvalSymlinks(repo.Root)
	if err != nil {
		return project.Repository{}, false, err
	}
	*c = context{Repository: repo, Provider: provider.Name, Stamp: stamp}
	if provider.Builtin {
		c.gitPaths()
		c.Stamp = c.gitStamp(stamp)
	} else if filepath.IsLocal(a.Watch) {
		c.Watch = filepath.Join(repo.Root, a.Watch)
	}
	if strings.ContainsAny(c.Watch, "\r\n") {
		c.Watch = ""
	}
	return repo, true, nil
}
