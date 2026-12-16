package status

import (
	"strconv"
	"strings"
	"unicode"

	"stowaway/internal/commands/internal/inspection"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

type statusFilter struct {
	types                                   map[string]bool
	issues, quiet, omitEmpty, json, literal bool
}

// Remaining reports issues after linking without a second success message.
func Remaining(p *worktree.Tree) (int, error) {
	return run(p, nil, statusFilter{issues: true, omitEmpty: true})
}

func run(p *worktree.Tree, args []string, filter statusFilter) (int, error) {
	inv, err := discover(p)
	if err != nil {
		return 2, err
	}
	keys, explicit, err := inspection.Select(p, args, inv.Paths, filter.literal)
	if err != nil {
		return 2, err
	}
	var files []fileStatus
	attention, exitCode := 0, 0
	if err := p.Storage.CheckHistory(); err != nil {
		if filter.quiet {
			return 2, err
		}
		if !filter.json {
			output.Warn("Incomplete status: " + err.Error())
		}
		attention, exitCode = 1, 1
	}
	for _, key := range keys {
		s, err := inv.inspect(p, key)
		if err != nil {
			return 2, err
		}
		if len(filter.types) > 0 && !filter.types[s.kind.statusType()] {
			continue
		}
		if s.category() == needsAttention {
			attention++
		} else if filter.issues {
			continue
		}
		if s.inspectErr != nil {
			exitCode = 1
		}
		if filter.quiet {
			continue
		}
		if !filter.json && strings.IndexFunc(s.target, unicode.IsControl) >= 0 {
			s.target = strconv.Quote(s.target)
		}
		if !filter.json && len(keys) == 1 && explicit[key] {
			if err := showFile(p, inv, s); err != nil {
				return 2, err
			}
			return exitCode, nil
		}
		files = append(files, s)
	}
	if filter.json {
		return exitCode, writeJSON(p, inv, files)
	}
	if filter.quiet {
		if attention > 0 {
			return 0, nil
		}
		return 1, nil
	}
	if filter.issues && attention == 0 {
		if !filter.omitEmpty {
			output.Result("No issues found", output.SuccessMarker)
		}
		return 0, nil
	}
	printSummary(p, files, attention, inv, filter)
	printProject(p, "")
	for _, store := range inv.Visible {
		dir, err := p.Storage.StoreDir(store)
		if err != nil {
			return 2, err
		}
		printStore(store, dir, inv.UseDefault)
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
		multipleStores: len(inv.Visible) > 1, connected: !inv.UseDefault,
	}
	printDetails(s.target, s.ignored)
	printProject(p, "  ")
	if s.owner != "" {
		dir, err := p.Storage.StoreDir(s.owner)
		if err != nil {
			return err
		}
		output.Detail("  Store: " + s.owner)
		if s.stored || s.kind == linkedFile {
			snap, e := p.Storage.SnapshotPath(s.owner, s.key, false)
			if e != nil {
				return e
			}
			label := "Shared file"
			if s.tree {
				label = "Shared directory"
			}
			output.PathField(label, snap)
		} else {
			output.PathField("Directory", dir)
		}
	} else {
		visible := inv.Visible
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
