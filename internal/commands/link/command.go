package link

import (
	"errors"
	"path/filepath"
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
	c := execution.Command(code, "link [file...]", "Share files or restore missing links", cobra.ArbitraryArgs, handle)
	execution.StorageFlag(c)
	c.Flags().Bool("use-local", false, "Replace shared contents in every linked copy")
	c.Flags().Bool("use-shared", false, "Discard local edits and use the shared version")
	c.Flags().Bool("prune", false, "Remove broken Stowaway links")
	DefaultFlags(c)
	c.Long = `Link ignored files to share edits across working copies. Quote patterns so Stowaway expands them.

Without paths, restore missing files and auto-share new ignored files matching your config. Existing local versions and external links stay in place. Direction flags apply to all ignored files already in the store under this directory. Use --dry-run to preview changes.`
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
	if !opts.DryRun {
		if err := p.EnsureConfig(); err != nil {
			return 2, err
		}
	}
	// A stored literal such as foo[1].env takes precedence over a glob even
	// when it has not yet been restored in this working copy.
	var source string
	var err error
	for _, arg := range args {
		if strings.ContainsAny(arg, "*?[") {
			source, err = batch.Store(p, opts.Storage, true)
			if err != nil {
				return 2, err
			}
			break
		}
	}
	var shared string
	if source != "" {
		dir, err := p.Storage.StoreDir(source)
		if err != nil {
			return 2, err
		}
		shared = filepath.Join(dir, p.Project, p.Scope)
		if err := filesystem.CheckDirectories(dir, shared); err != nil {
			return 2, err
		}
	}
	keys, problems := selection.Expand(p.Root, filepath.Join(p.Root, p.Scope), shared, args, opts.Mode == "use-shared")
	if len(problems) > 0 && len(keys) == 0 {
		output.Failures("Nothing linked", problems)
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
		return selected(p, keys, store, opts, problems, stop, nil)
	}
	if opts.DryRun {
		output.Heading("Preview · no files will change")
		return run(func() bool { return false })
	}
	return execution.Write(p, run)
}
