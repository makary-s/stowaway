package status

import (
	"stowaway/internal/commands/internal/inspection"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, args []string, filter map[string]bool, quiet bool) (int, error) {
	inv, err := discover(p)
	if err != nil {
		return 2, err
	}
	keys, explicit, err := inspection.Select(p, args, inv.paths)
	if err != nil {
		return 2, err
	}
	var files []fileStatus
	attention, exitCode := 0, 0
	for _, key := range keys {
		s, err := inv.inspect(p, key)
		if err != nil {
			return 2, err
		}
		if len(filter) > 0 && !filter[s.kind.statusType()] {
			continue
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
		if len(keys) == 1 && explicit[key] {
			if err := showFile(p, inv, s); err != nil {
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
	printSummary(p, files, attention, inv, len(filter) > 0)
	printProject(p, "")
	for _, store := range inv.visible {
		dir, err := p.Storage.StoreDir(store)
		if err != nil {
			return 2, err
		}
		printStore(store, dir, inv.useDefault)
	}
	return exitCode, nil
}

// Preserve the parts already reported if a later detail cannot be read.
func showFile(p *worktree.Tree, inv *inventory, s fileStatus) error {
	different, err := s.differentVersions(p)
	if err != nil {
		return err
	}
	printFile(p, s)
	context := hintContext{
		detail: true, onePath: true, differentVersions: different,
		multipleStores: len(inv.visible) > 1, connected: !inv.useDefault,
	}
	printDetails(s.target, s.ignored)
	printProject(p, "  ")
	if s.owner != "" {
		dir, err := p.Storage.StoreDir(s.owner)
		if err != nil {
			return err
		}
		printOwner(s, dir, p.Project)
	} else {
		visible := inv.visible
		if s.otherStore {
			visible = s.candidates
		}
		printMultipleStores()
		for _, name := range visible {
			dir, err := p.Storage.StoreDir(name)
			if err != nil {
				return err
			}
			printStoreOption(name, dir)
		}
	}
	output.Say("")
	if s.kind == externalLink {
		output.Indented("Edits go to the external target. Relinking leaves that file in place.")
	}
	output.Hint(s.hint(output.ScopedPath(p.Scope, s.key), context, p.IgnoreFiles))
	return nil
}
