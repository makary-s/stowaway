package link

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/project"
	"stowaway/internal/selection"
	"stowaway/internal/storage"
	"stowaway/internal/worktree"
)

func (a *plan) planMerge(p *worktree.Tree, store string) error {
	files, err := p.Storage.MergeFiles(store, a.key)
	if err != nil {
		return err
	}
	a.action = "merge"
	a.union, err = p.Paths.PlanUnion(a.work, files, func(rel, target string) (bool, error) {
		owner, err := p.Storage.SnapshotOwner(target, filepath.Join(a.key, rel))
		return owner == store, err
	})
	return err
}

func mergeHint(p *worktree.Tree, key, store string, opts execution.Options, cause error) error {
	overlap, files := errors.AsType[*storage.FileOverlap](cause)
	outside := errors.Is(cause, project.ErrLinkNotIgnored) || errors.Is(cause, project.ErrDirectoryNotIgnored)
	if opts.Mode != "" || (!files && !outside) {
		return cause
	}
	if files && (overlap.Store != store || overlap.Key == key) {
		return cause
	}
	children, err := p.Storage.MergeFiles(store, key)
	if err != nil {
		return cause
	}
	path := output.ScopedPath(p.Scope, key)
	var msg strings.Builder
	if outside {
		fmt.Fprintln(&msg, cause)
	}
	fmt.Fprintf(&msg, "Already shared separately in %s:\n", store)
	for _, child := range slices.Sorted(maps.Keys(children)) {
		fmt.Fprintln(&msg, "  "+output.ErrorCode(output.ScopedPath(p.Scope, filepath.Join(key, child))))
	}
	flags := " --merge"
	if outside || opts.Force {
		flags += " --force"
	}
	if opts.Storage != "" {
		flags += " -s " + output.Arg(store)
	}
	if selection.HasGlob(path) {
		flags += " --literal"
	}
	fmt.Fprintf(&msg, "To combine them into one shared directory, run\nstowaway%s %s", flags, hints.PathArg(path))
	code := "conflict"
	if outside {
		code = "not_ignored"
	}
	return execution.Problem{Code: code, Message: msg.String()}
}
