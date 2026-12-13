package status

import (
	"maps"
	"os"
	"path/filepath"
	"slices"

	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, requested string, quiet bool) (int, error) {
	inv, err := discover(p)
	if err != nil {
		return 2, err
	}
	var keys []string
	if requested != "" {
		keys = []string{requested}
	} else {
		keys = slices.Sorted(maps.Keys(inv.paths))
	}
	var files []fileStatus
	attention, exitCode := 0, 0
	for _, key := range keys {
		s, err := inv.inspect(p, key)
		if err != nil {
			return 2, err
		}
		if s.inspectErr != nil {
			exitCode = 1
		}
		if s.category() == needsAttention {
			attention++
		}
		if quiet {
			continue
		}
		if requested != "" {
			if err := showFile(p, inv.visible, s); err != nil {
				return 2, err
			}
			return exitCode, nil
		}
		files = append(files, s)
	}
	if quiet {
		if attention > 0 {
			return 0, nil
		}
		return 1, nil
	}
	printSummary(p.Scope, files, attention, len(inv.visible) > 1)
	for _, store := range inv.visible {
		dir, err := p.Storage.StoreDir(store)
		if err != nil {
			return 2, err
		}
		printStore(p.Scope, store, dir, inv.useDefault, inv.locations[store])
	}
	return exitCode, nil
}

// Preserve the parts already reported if a later detail cannot be read.
func showFile(p *worktree.Tree, visible []string, s fileStatus) error {
	different, err := s.differentVersions(p)
	if err != nil {
		return err
	}
	printFile(p.Scope, s, hintContext{singleFile: true, multipleStores: len(visible) > 1, differentVersions: different})
	target := ""
	if s.kind == externalLink || s.kind == brokenLink {
		target, err = os.Readlink(filepath.Join(p.Root, s.key))
		if err != nil {
			return err
		}
	}
	printDetails(target, s.ignored)
	if s.owner != "" {
		dir, err := p.Storage.StoreDir(s.owner)
		if err != nil {
			return err
		}
		printOwner(s, dir, p.Project)
		return nil
	}
	printMultipleStores()
	for _, name := range visible {
		dir, err := p.Storage.StoreDir(name)
		if err != nil {
			return err
		}
		printStoreOption(name, dir)
	}
	return nil
}
