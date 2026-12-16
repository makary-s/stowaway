// Package inspection selects known paths for the read-only status and diff commands.
package inspection

import (
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

// Select includes both kinds of known paths in read-only globs.
func Select(p *worktree.Tree, args []string, known map[string]bool, literal bool) ([]string, map[string]bool, error) {
	paths := make(map[string]selection.Kind, len(known))
	for key := range known {
		paths[key] = selection.Any
	}
	selector := selection.Selector{Root: p.Root, Scope: p.Scope, Known: paths}
	return selector.Inspect(args, literal)
}
