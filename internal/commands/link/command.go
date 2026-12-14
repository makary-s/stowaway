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

func New(code *int) *cobra.Command {
	c := execution.Command(code, "link [path...]", "Share files or restore missing links", cobra.ArbitraryArgs, execution.Mutation(handle))
	execution.StorageFlag(c)
	execution.JSONFlag(c)
	c.Flags().Bool("replace-symlinks", false, "Allow a direction flag to replace external links, including links inside displaced directories")
	c.Flags().Bool("use-local", false, "Replace shared contents in every linked copy")
	c.Flags().Bool("use-shared", false, "Discard local edits and use the shared version")
	c.Flags().Bool("prune", false, "Remove broken Stowaway links")
	c.Flags().Bool("literal", false, "Treat file names literally, without expanding globs")
	c.Flags().Bool("restore-only", false, "Restore only the named missing files, leaving existing files alone")
	c.Flags().StringArray("expect", nil, "Require a version from show --shared --json or absent for a new file")
	DefaultFlags(c)
	c.Long = `Link an ignored file or an entire directory with one symlink. Quote globs. Use a trailing / to match directories and ** to match individual files.

Without paths, restore missing files and auto-share new ignored files matching your config. Existing local versions and external links stay in place. Direction flags apply to all ignored files already in the store under this directory. Replacing a directory replaces its entire tree. External links are protected unless you add --replace-symlinks. Use --dry-run to preview changes.`
	c.Example = "stowaway link .env\nstowaway link\nstowaway link --use-shared 'services/*/.env'\nstowaway link --use-local --dry-run"
	return c
}

func DefaultFlags(c *cobra.Command) {
	c.Flags().Bool("dry-run", false, "Preview changes without writing files")
	c.Flags().Bool("no-auto-share", false, "Skip automatic sharing of new files for this run")
}

func handle(args []string, opts execution.Options) (int, error) {
	p, err := worktree.Load(true)
	if err != nil {
		return 2, err
	}
	return Run(p, args, opts, false)
}

func Run(p *worktree.Tree, args []string, opts execution.Options, setup bool) (int, error) {
	if opts.ReplaceSymlinks && opts.Mode == "" {
		return 2, errors.New("Choose --use-local or --use-shared with --replace-symlinks.")
	}
	if opts.RestoreOnly {
		if opts.Mode != "" || opts.Prune || opts.Expect != "" {
			return 2, errors.New("--restore-only cannot replace versions or remove links.")
		}
		opts.Literal = true
	}
	if opts.Expect != "" {
		if len(args) != 1 || opts.Prune || (opts.Expect == "absent" && opts.Mode == "use-shared") || (opts.Expect != "absent" && opts.Mode == "") {
			return 2, errors.New("Use --expect with one file and --use-local or --use-shared. For a new file use --expect absent.")
		}
		opts.Literal = true
	}
	if opts.Literal && len(args) == 0 {
		return 2, errors.New("Choose at least one file to link by name.")
	}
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
			return restore(p, store, opts, stop, setup && !opts.DryRun)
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
		return selected(p, keys, store, opts, problems, stop, nil)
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
	keys, failures := selection.Expand(p.Root, filepath.Join(p.Root, p.Scope), shared, args, opts.Mode == "use-shared", directories, opts.Directories)
	problems := make([]string, 0, len(failures))
	for _, failure := range failures {
		problems = append(problems, failure.Argument+": "+failure.Err.Error())
		if opts.JSON {
			opts.Report.Failure(failure.Argument, failure.Err)
		}
	}
	return keys, problems, source, nil
}
