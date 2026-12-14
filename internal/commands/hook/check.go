package hook

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"

	"stowaway/internal/commands/internal/inspection"
	"stowaway/internal/project"
	"stowaway/internal/storage"
	"stowaway/internal/worktree"
)

type session struct {
	Context context
	Seen    map[string]string // project-relative path → physical store
}

// Bash supplies the previous session as data on stdin. The first two output
// lines are session data and a watch path. Any remaining lines are for display.
func Check() error {
	var previous session
	if err := json.NewDecoder(os.Stdin).Decode(&previous); err != nil {
		previous = session{}
	}
	next := previous
	cfg, err := project.Resolve(next.Context.lookup)
	var message string
	if errors.Is(err, project.ErrOutside) {
		next = session{}
	} else if err != nil {
		return err
	} else {
		if next.Context.Repository != previous.Context.Repository || next.Context.Provider != previous.Context.Provider || next.Context.Watch != previous.Context.Watch || next.Seen == nil {
			next.Seen = map[string]string{}
		}
		catalog, err := storage.Open(cfg.Directory, cfg.Scope, cfg.Project)
		if err != nil {
			return err
		}
		message, err = next.reminder(&worktree.Tree{Config: cfg, Storage: catalog})
		if err != nil {
			return err
		}
	}
	data, err := json.Marshal(next)
	if err != nil {
		return err
	}
	fmt.Printf("%s\n%s\n%s", data, next.Context.Watch, message)
	return nil
}

func (s *session) reminder(p *worktree.Tree) (string, error) {
	inv, err := inspection.Stored(p)
	if err != nil {
		return "", err
	}
	count := 0
	hasDirectory := false
	fresh := false
	// Only forget a previous reminder after observing the path again. A
	// neighbouring scope can select a different store for the same key.
	for key := range inv.Paths {
		if p.Paths.Check(key) != nil {
			continue
		}
		_, info, err := p.Inspect(key)
		if err != nil {
			return "", err
		}
		if info != nil {
			delete(s.Seen, key)
			continue
		}
		owner := inv.Owner(key)
		if !slices.Contains(inv.Snapshots[key], owner) {
			continue
		}
		if p.Ignored == nil {
			if err := p.LoadRules(); err != nil {
				return "", err
			}
		}
		ignored, err := p.Ignored(key)
		if err != nil {
			return "", err
		}
		if !ignored {
			continue
		}
		tree, err := p.Storage.IsDirectory(owner, key)
		if err != nil {
			return "", err
		}
		if tree {
			if p.CheckDirectory(key) != nil || p.CheckStoredTree(owner, key) != nil {
				continue
			}
			hasDirectory = true
		} else if p.CheckFile(key) != nil {
			continue
		}
		dir, err := p.Storage.StoreDir(owner)
		if err != nil {
			return "", err
		}
		if s.Seen[key] != dir {
			fresh = true
			s.Seen[key] = dir
		}
		count++
	}
	if !fresh {
		return "", nil
	}
	files := "files"
	if count == 1 {
		files = "file"
	}
	if hasDirectory {
		files = "items"
		if count == 1 {
			files = "directory"
		}
	}
	return fmt.Sprintf("%d missing %s · stowaway status --type missing", count, files), nil
}
