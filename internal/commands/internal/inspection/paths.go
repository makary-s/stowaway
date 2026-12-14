// Package inspection selects known paths for the read-only status and diff commands.
package inspection

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bmatcuk/doublestar/v4"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/worktree"
)

// Select expands directories against the inventory, including subtrees that
// have not yet been restored. Explicit files outside the inventory still need
// an explanation, even when there is no version on either side.
func Select(p *worktree.Tree, args []string, known map[string]bool, literal bool) (keys []string, explicit map[string]bool, err error) {
	if len(args) == 0 {
		return slices.Sorted(maps.Keys(known)), nil, nil
	}
	selected := map[string]bool{}
	explicit = map[string]bool{}
	for _, arg := range args {
		if !literal && arg != "" && filepath.Clean(arg) == "." {
			maps.Copy(selected, known)
			continue
		}
		key, err := execution.Path(p.Root, arg)
		if err != nil {
			return nil, nil, err
		}
		if !literal && !known[key] {
			_, info, err := p.Inspect(key)
			if err != nil {
				return nil, nil, err
			}
			if info == nil && strings.ContainsAny(arg, "*?[") {
				pattern, _ := filepath.Rel(p.Scope, key)
				matched := false
				for name := range known {
					path, _ := filepath.Rel(p.Scope, name)
					// Every hidden component must have an explicit leading dot.
					if strings.Count("/"+pattern, "/.") != strings.Count("/"+path, "/.") {
						continue
					}
					ok, err := doublestar.Match(pattern, path)
					if err != nil {
						return nil, nil, err
					}
					if ok {
						selected[name] = true
						matched = true
					}
				}
				if matched {
					continue
				}
				// Brackets can be literal parts of a missing path.
				if strings.ContainsAny(pattern, "*?") {
					return nil, nil, fmt.Errorf("No known files match %q. Check the pattern and include leading dots explicitly.", arg)
				}
			}
			dir := info != nil && info.IsDir()
			if dir || info == nil {
				for name := range known {
					if strings.HasPrefix(name, key+"/") {
						selected[name] = true
						dir = true
					}
				}
			}
			if dir {
				continue
			}
		}
		selected[key], explicit[key] = true, true
	}
	return slices.Sorted(maps.Keys(selected)), explicit, nil
}
