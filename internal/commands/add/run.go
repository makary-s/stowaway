package add

import (
	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/worktree"
)

type pathFailure struct {
	key string
	err error
}

type addResult struct {
	added, linked []string
	failure       pathFailure
}

func run(p *worktree.Tree, keys []string, selected string, force bool, problems []string, stop func() bool) (int, error) {
	store, err := batch.Store(p, selected, true)
	if err != nil {
		return 2, err
	}
	var plans, conflicts []addPlan
	var failures []pathFailure
	replaced := map[string]bool{}
	for _, key := range keys {
		if stop() {
			break
		}
		a, err := inspectAdd(p, store, key)
		if err != nil {
			failures = append(failures, pathFailure{a.key, err})
			continue
		}
		plans = append(plans, a)
		if a.action != "linked" {
			replaced[a.work] = true
		}
		if a.action == "overwrite" {
			replaced[a.snap] = true
		}
	}
	for _, a := range plans {
		if stop() {
			break
		}
		if err := a.checkChain(replaced); err != nil {
			failures = append(failures, pathFailure{a.key, err})
			continue
		}
		if a.link != "" || a.action == "overwrite" {
			conflicts = append(conflicts, a)
		}
	}
	if !stop() && (len(problems) > 0 || len(failures) > 0 || (!force && len(conflicts) > 0)) {
		reportBlocked(p.Scope, problems, failures, conflicts)
		return 2, nil
	}
	var result addResult
	for _, a := range plans {
		if stop() {
			break
		}
		changed := a.action != "linked" || p.Storage.Removed(store, a.key) || p.Storage.Detached(a.key)
		if err := a.apply(p, store, replaced); err != nil {
			result.failure = pathFailure{a.key, err}
			break
		}
		if changed {
			result.added = append(result.added, a.key)
		} else {
			result.linked = append(result.linked, a.key)
		}
	}
	reportAdded(p.Scope, store, p.Storage.DefaultStore(), result, stop)
	if result.failure.err != nil {
		return 2, result.failure.describe(p.Scope)
	}
	return 0, nil
}
