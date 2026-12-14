package link

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

func AddFlags(c *cobra.Command) {
	c.Flags().Bool("auto", false, "Share ignored paths selected by your config")
	execution.StorageFlag(c)
	execution.JSONFlag(c)
	c.Flags().Bool("replace-symlinks", false, "Allow replacing external links, even inside folders")
	c.Flags().Bool("use-local", false, "Update all linked copies from the selected paths")
	c.Flags().Bool("use-shared", false, "Discard local edits to the selected paths")
	c.Flags().Bool("prune", false, "Remove broken Stowaway links")
	c.Flags().Bool("literal", false, "Treat file names literally, without expanding globs")
	c.Flags().Bool("restore-only", false, "Only restore missing files at the given paths")
	c.Flags().StringArray("expect", nil, "Require a version from show --shared --json or absent for a new file")
	c.Flags().Bool("dry-run", false, "Preview changes without writing files")
}

func Validate(args []string, opts execution.Options) error {
	if opts.Auto && len(args) > 0 {
		return errors.New("Choose either explicit paths or --auto.\n  To share one file\nstowaway .env\nTo share automatically\nstowaway --auto")
	}
	if opts.Auto && (opts.Storage != "" || opts.Prune || opts.Mode != "" || opts.ReplaceSymlinks || opts.Literal || opts.RestoreOnly || opts.Expect != "") {
		return errors.New("Use --auto on its own or with --dry-run and --json.")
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
	opts.Literal = opts.Literal || opts.RestoreOnly || opts.Expect != ""
	if !opts.DryRun {
		if err := p.EnsureConfig(); err != nil {
			return 2, err
		}
	}
	opts.Directories = map[string]bool{}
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
	if opts.Literal {
		var keys, problems []string
		for _, arg := range args {
			key, err := execution.Path(p.Root, arg)
			if err != nil {
				if opts.JSON {
					opts.Report.Failure(arg, err)
				}
				problems = append(problems, arg+": "+err.Error())
				continue
			}
			if strings.HasSuffix(arg, "/") {
				opts.Directories[key] = true
			}
			keys = append(keys, key)
		}
		slices.Sort(keys)
		return slices.Compact(keys), problems, "", nil
	}
	// A stored literal such as foo[1].env takes precedence over a glob even
	// when it has not yet been restored in this working copy.
	var source string
	var err error
	for _, arg := range args {
		if strings.ContainsAny(arg, "*?[") {
			source, err = batch.Store(p, opts.Storage, true)
			if err != nil {
				return nil, nil, "", err
			}
			break
		}
	}
	var shared string
	if source != "" {
		dir, err := p.Storage.StoreDir(source)
		if err != nil {
			return nil, nil, "", err
		}
		shared = filepath.Join(dir, p.Project, p.Scope)
		if err := filesystem.CheckDirectories(dir, shared); err != nil {
			return nil, nil, "", err
		}
	}
	var directories []string
	if source != "" && opts.Mode == "use-shared" {
		directories, err = p.Storage.DirectoryKeys(source)
		if err != nil {
			return nil, nil, "", err
		}
	}
	keys, failures := selection.Expand(p.Paths, p.Root, filepath.Join(p.Root, p.Scope), shared, args, opts.Mode == "use-shared", directories, opts.Directories)
	problems := make([]string, 0, len(failures))
	for _, failure := range failures {
		problems = append(problems, failure.Argument+": "+failure.Err.Error())
		if opts.JSON {
			opts.Report.Failure(failure.Argument, failure.Err)
		}
	}
	return keys, problems, source, nil
}
