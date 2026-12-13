package execution

import "stowaway/internal/worktree"

type Operation func(*worktree.Tree, []string, Options, func() bool) (int, error)

// Files resolves explicit paths before locking. Preview never opens a writer.
func Files(needRules bool, run Operation) Handler {
	return func(args []string, opts Options) (int, error) {
		p, err := worktree.Load(needRules)
		if err != nil {
			return 2, err
		}
		if len(args) > 0 {
			key, err := Path(p.Root, args[0])
			if err != nil {
				return 2, err
			}
			args = []string{key}
		}
		if opts.Mode == "dry-run" {
			return run(p, args, opts, func() bool { return false })
		}
		return Write(p, func(stop func() bool) (int, error) { return run(p, args, opts, stop) })
	}
}

// Write refreshes storage state under the lock after unlocked discovery.
func Write(p *worktree.Tree, run func(stop func() bool) (int, error)) (int, error) {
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
	if err = p.Storage.Reload(); err != nil {
		return 2, err
	}

	code, err := run(stop)
	if stop() {
		code = exitSignal()
	}
	return code, err
}
