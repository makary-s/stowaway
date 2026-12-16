package link

import (
	"errors"
	"slices"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

func AddFlags(c *cobra.Command) {
	execution.StorageFlag(c)
	execution.JSONFlag(c)
	c.Flags().Bool("replace-symlinks", false, "Allow replacing external links, even inside folders")
	c.Flags().Bool("use-local", false, "Update all linked copies from the selected paths")
	c.Flags().Bool("use-shared", false, "Discard local edits to the selected paths")
	c.Flags().Bool("merge", false, "Combine a local directory with its separately shared files")
	_ = c.Flags().MarkHidden("merge")
	c.Flags().Bool("force", false, "Bypass ignore rules once for exact paths or all missing links")
	c.Flags().Bool("prune", false, "Remove broken Stowaway links")
	c.Flags().Bool("literal", false, "Treat file names literally, without expanding globs")
	c.Flags().Bool("restore-only", false, "Only restore missing files at the given paths")
	c.Flags().StringArray("expect", nil, "Require a version from show --shared --json or absent for a new file")
	c.Flags().Bool("dry-run", false, "Preview changes without writing files")
}

func Validate(args []string, opts execution.Options) error {
	if opts.Mode == "merge" {
		if len(args) != 1 || opts.Prune || opts.RestoreOnly || opts.ReplaceSymlinks || opts.Expect != "" ||
			(!opts.Literal && selection.HasGlob(args[0])) {
			return errors.New("Use --merge with one exact directory path and no replacement flags.")
		}
	}
	if opts.Force {
		if opts.Prune {
			return errors.New("Run --prune separately from --force.")
		}
		for _, path := range args {
			if !opts.Literal && selection.HasGlob(path) {
				return errors.New("Use exact paths with --force. For a literal name containing glob characters, add --literal.")
			}
		}
	}
	if opts.Mode != "" && len(args) == 0 {
		return errors.New("Choose a path or a quoted glob with --use-local or --use-shared.")
	}
	if opts.Prune && opts.Mode != "" {
		return errors.New("Remove broken links separately from replacing versions.")
	}
	if opts.ReplaceSymlinks && opts.Mode == "" {
		return errors.New("Choose --use-local or --use-shared with --replace-symlinks.")
	}
	if opts.RestoreOnly && (opts.Mode != "" || opts.Prune || opts.Expect != "") {
		return errors.New("--restore-only cannot replace versions or remove links.")
	}
	if opts.Expect != "" {
		if len(args) != 1 || opts.Prune || (opts.Expect == "absent" && opts.Mode == "use-shared") || (opts.Expect != "absent" && opts.Mode == "") {
			return errors.New("Use --expect with one file and --use-local or --use-shared. For a new file use --expect absent.")
		}
	}
	if (opts.Literal || opts.RestoreOnly) && len(args) == 0 {
		return errors.New("Choose at least one file to link by name.")
	}
	return nil
}

func Run(p *worktree.Tree, args []string, opts execution.Options, showIssues bool) (int, error) {
	execution.PreviewMerge(p, opts)
	opts.Literal = opts.Mode == "merge" || opts.Force || opts.Literal || opts.RestoreOnly || opts.Expect != ""
	if !opts.DryRun {
		if err := p.EnsureConfig(); err != nil {
			return 2, err
		}
	}
	opts.Kinds = map[string]selection.Kind{}
	keys, problems, source, err := selectPaths(p, args, opts)
	if err != nil {
		return 2, err
	}
	if len(problems) > 0 && len(keys) == 0 {
		if !opts.JSON {
			output.Failures("Nothing linked", problems)
		}
		return 2, nil
	}
	run := func(stop func() bool) (int, error) {
		store, err := batch.Store(p, opts.Storage, true)
		if err != nil {
			return 2, err
		}
		if source != "" && store != source {
			return 2, errors.New("Store changed during file selection. Check stowaway status and retry.")
		}
		if len(args) == 0 {
			return restore(p, store, opts, stop, showIssues)
		}
		if opts.RestoreOnly {
			code, err := restoreOnly(p, keys, store, opts, stop)
			if len(problems) > 0 {
				if !opts.JSON {
					output.Failures("Failed to restore", problems)
				}
				code = max(code, 1)
			}
			return code, err
		}
		return selected(p, keys, store, opts, problems, stop)
	}
	if opts.DryRun {
		if !opts.JSON {
			output.Heading("Preview · no files will change")
		}
		return run(func() bool { return false })
	}
	return execution.Write(p, run)
}

func selectPaths(p *worktree.Tree, args []string, opts execution.Options) ([]string, []string, string, error) {
	selector := selection.Selector{Root: p.Root, Scope: p.Scope}
	var source string
	if !opts.Literal && slices.ContainsFunc(args, selection.HasGlob) {
		var err error
		source, err = batch.Store(p, opts.Storage, true)
		if err != nil {
			return nil, nil, "", err
		}
		inv, err := p.Storage.Inventory(source)
		if err != nil {
			return nil, nil, "", err
		}
		selector.Known = make(map[string]selection.Kind, len(inv.Keys))
		for _, key := range inv.Keys {
			selector.Known[key] = selection.File
		}
		for _, key := range inv.Directories {
			selector.Known[key] = selection.Directory
		}
		if opts.Mode == "use-shared" {
			selector.Boundaries, err = sharedBoundaries(p, source)
			if err != nil {
				return nil, nil, "", err
			}
		}
		if opts.Prune {
			broken, err := p.BrokenLinks()
			if err != nil {
				return nil, nil, "", err
			}
			selector.Prunable = make(map[string]selection.Kind, len(broken))
			for key, owner := range broken {
				if opts.Storage != "" && owner != source {
					continue
				}
				kind, err := p.BrokenKind(owner, key)
				if err != nil {
					return nil, nil, "", err
				}
				selector.Prunable[key] = kind
			}
		}
	}
	matches, failures := selector.Expand(p.Paths, args, opts.Literal, opts.Mode == "use-shared")
	keys := make([]string, len(matches))
	for i, match := range matches {
		keys[i] = match.Path
		opts.Kinds[match.Path] = match.Kind
	}
	problems := make([]string, 0, len(failures))
	for _, failure := range failures {
		problems = append(problems, failure.Argument+": "+failure.Err.Error())
		if opts.JSON {
			opts.Report.Failure(failure.Argument, failure.Err)
		}
	}
	return keys, problems, source, nil
}

// Directory ownership applies across stores even when drop --keep removed
// the last link selecting a non-default store. Scoped inventories omit the
// scope itself and its ancestors.
func sharedBoundaries(p *worktree.Tree, source string) (map[string]bool, error) {
	dirs := map[string]bool{}
	if p.Scope != "" {
		parent, err := p.Storage.DirectoryOwner(p.Scope)
		if err != nil {
			return nil, err
		}
		if parent != "" {
			dirs[p.Scope] = true
			return dirs, nil
		}
	}
	for _, store := range p.Storage.StoreNames() {
		if p.Scope != "" {
			dir, err := p.Storage.IsDirectory(store, p.Scope)
			if err != nil {
				return nil, err
			}
			if dir {
				dirs[p.Scope] = true
				return dirs, nil
			}
		}
		if store == source {
			continue
		}
		inv, err := p.Storage.Inventory(store)
		if err != nil {
			return nil, err
		}
		for _, key := range inv.Directories {
			dirs[key] = true
		}
	}
	return dirs, nil
}
