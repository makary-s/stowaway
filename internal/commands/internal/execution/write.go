package execution

import (
	"strings"

	"stowaway/internal/selection"
	"stowaway/internal/worktree"
)

type Operation func(*worktree.Tree, []string, Options, func() bool) (int, error)

// Files resolves explicit paths before locking. Preview never opens a writer.
func Files(needRules bool, run Operation) Handler {
	return func(args []string, opts Options) (int, error) {
		p, err := worktree.Load(needRules, worktree.Mutation(opts.DryRun))
		if err != nil {
			return 2, err
		}
		opts.Kinds = map[string]selection.Kind{}
		for i, arg := range args {
			key, err := selection.Path(p.Root, p.Scope, arg)
			if err != nil {
				return 2, err
			}
			if strings.HasSuffix(arg, "/") {
				opts.Kinds[key] = selection.Directory
			}
			args[i] = key
		}
		if opts.DryRun {
			PreviewMerge(p, opts)
			return run(p, args, opts, func() bool { return false })
		}
		return Write(p, func(stop func() bool) (int, error) { return run(p, args, opts, stop) })
	}
}

// Write refreshes storage state under the lock after unlocked discovery.
func Write(p *worktree.Tree, run func(stop func() bool) (int, error)) (int, error) {
	return write(p, true, run)
}

func WriteCatalog(p *worktree.Tree, run func(stop func() bool) (int, error)) (int, error) {
	return write(p, false, run)
}

func write(p *worktree.Tree, projectFiles bool, run func(stop func() bool) (int, error)) (int, error) {
	exitSignal, closeSignals, err := watchSignals()
	if err != nil {
		return 2, err
	}
	defer closeSignals()
	stop := func() bool { return exitSignal() != 0 }
	lock, err := p.Storage.Lock()
	if err != nil {
		return 2, err
	}
	defer lock.Close()
	if projectFiles {
		err = commitIdentity(p, true)
		if err == nil {
			err = p.Storage.CheckHistory()
		}
	} else {
		err = p.Storage.Reload()
		if err == nil {
			err = p.Storage.CheckUnion()
		}
		if err == nil && p.Storage.PendingMerge() {
			err = mergeRequired
		}
	}
	if err != nil {
		return 2, err
	}

	code, err := run(stop)
	if stop() {
		code = exitSignal()
	}
	return code, err
}
