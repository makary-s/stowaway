package batch

import (
	"errors"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

// Store resolves the target from the links visible in the current subtree.
// Linking files must keep the subtree on one store. Snapshot-only operations
// can select an explicit store even in a mixed subtree.
func Store(p *worktree.Tree, selected string, linking bool) (string, error) {
	connected, err := p.Connected()
	if err != nil {
		return "", err
	}
	if len(connected) > 1 && (selected == "" || linking) {
		return "", mixedStores(connected)
	}
	if selected == "" {
		selected = p.Storage.DefaultStore()
		if len(connected) > 0 {
			selected = connected[0]
		}
	}
	if _, err := p.Storage.StoreDir(selected); err != nil {
		return "", err
	}
	if linking && len(connected) > 0 && connected[0] != selected {
		return "", otherStore(connected[0], selected)
	}
	return selected, nil
}

type results[R comparable] struct {
	groups   map[R][]string
	order    []R
	failures []failure
}

type failure struct {
	key string
	err error
}

// The zero result skips a path. Group by the operation's outcome, keeping
// first-seen order and any successes before a failure or interruption.
func Run[R comparable](scope, command string, keys []string, single bool, stop func() bool,
	update func(string) (R, error), describe func(R, string) Description, describeFailure FailureText, opts execution.Options,
) (int, error) {
	batch := results[R]{groups: make(map[R][]string)}
	var zero R
	for _, key := range keys {
		if stop() {
			break
		}
		result, err := update(key)
		if err != nil {
			if opts.JSON {
				path := output.ScopedPath(scope, key)
				if describeFailure != nil {
					if message := describeFailure(path, err); message != "" {
						err = errors.New(message)
					}
				}
				opts.Report.Failure(path, err)
			}
			batch.failures = append(batch.failures, failure{key, err})
			continue
		}
		if result == zero {
			continue
		}
		if opts.JSON {
			d := describe(result, "")
			opts.Report.Success(output.ScopedPath(scope, key), d.Action, d.Unchanged || d.CountOnly != nil, d.IgnoreBypassed)
			continue
		}
		if _, ok := batch.groups[result]; !ok {
			batch.order = append(batch.order, result)
		}
		batch.groups[result] = append(batch.groups[result], key)
	}

	if !opts.JSON {
		batch.report(scope, command, len(keys), describe, describeFailure)
	}
	if stop() {
		if !opts.JSON {
			interrupted(command)
		}
		return 0, nil
	}
	if len(batch.failures) > 0 {
		if single {
			return 2, nil
		}
		return 1, nil
	}
	if !opts.JSON && len(batch.groups) == 0 {
		empty(command)
	}
	return 0, nil
}
