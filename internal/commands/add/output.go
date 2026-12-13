package add

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
)

func (f pathFailure) describe(scope string) error {
	switch f.err {
	case errMissingFile:
		return errors.New("File not found. Check the path or run\n" + hints.Status(output.ScopedPath(scope, f.key)))
	case errNotIgnored:
		return errors.New("This file isn't ignored. Check your project's ignore rules before sharing it.")
	default:
		return f.err
	}
}

func reportBlocked(scope string, problems []string, failures []pathFailure, conflicts []addPlan) {
	for _, f := range failures {
		path := output.ErrorCode(output.ScopedPath(scope, f.key))
		problems = append(problems, path+": "+f.describe(scope).Error())
	}
	output.Fail("Nothing added.")
	if len(problems) > 0 {
		if len(conflicts) > 0 {
			output.Warn("\nBlocked even with " + output.ErrorCode("--force") + ":")
		}
		for _, msg := range problems {
			output.Problem("  " + msg)
		}
		if len(problems) > 1 || len(conflicts) > 0 {
			output.Problem("\nFix these paths or leave them out, then retry " + output.ErrorCode("add") + ".")
		}
	}
	if len(conflicts) == 0 {
		return
	}
	if len(problems) > 0 {
		output.Warn("\nAfter resolving the blockers, " + output.ErrorCode("--force") + " would:")
	} else {
		output.Problem("\nReview these changes before sharing your working version.")
		output.Warn("Running " + output.ErrorCode("add --force") + " would:")
	}
	hasLinks, overwrite := false, false
	for _, group := range []struct{ action, title string }{{"overwrite", "Overwrite existing snapshots"}, {"create", "Create snapshots"}, {"preserve", "Reuse identical snapshots"}} {
		var items []addPlan
		for _, a := range conflicts {
			if a.action == group.action {
				items = append(items, a)
			}
		}
		if len(items) == 0 {
			continue
		}
		output.Warn(fmt.Sprintf("\n%s (%d)", group.title, len(items)))
		if group.action == "overwrite" {
			overwrite = true
			output.Warn("  Other linked working copies will see the new contents.")
		}
		base := strings.TrimSuffix(items[0].link, output.ScopedPath(scope, items[0].key))
		shared := filepath.IsAbs(base) && strings.HasSuffix(base, "/")
		for _, a := range items {
			shared = shared && a.link == base+output.ScopedPath(scope, a.key)
		}
		for _, a := range items {
			output.ErrorLine("  " + output.ErrorCode(output.ScopedPath(scope, a.key)))
			if a.link != "" {
				hasLinks = true
				if !shared {
					output.ErrorLine("    From  " + output.ShortPath(a.link))
				}
			}
		}
		if shared {
			output.ErrorLine("  From  " + output.ShortPath(base))
		}
	}
	first := conflicts[0]
	output.ErrorLine("  To    " + output.ShortPath(strings.TrimSuffix(first.snap, output.ScopedPath(scope, first.key))))
	if hasLinks {
		output.Problem("\nWorking links will point to the snapshots. External source files stay in place.")
	}
	if !overwrite && len(problems) == 0 {
		output.Warn("No snapshots will be overwritten.")
	}
}

func reportAdded(scope, store, defaultStore string, result addResult, stop func() bool) {
	added := output.ScopedPaths(scope, result.added)
	linked := output.ScopedPaths(scope, result.linked)
	if output.Interactive() {
		if len(added) > 0 {
			output.Group("Added to "+store, added, output.SuccessMarker)
			if result.failure.err == nil && !stop() {
				explicitStore := store
				if store == defaultStore {
					explicitStore = ""
				}
				output.Hint(hints.Sync("To share edits in another working copy, run", explicitStore))
			}
		}
		output.Group("Already linked", linked, output.NeutralMarker)
	} else {
		output.Say(fmt.Sprintf("Added: %d", len(added)))
		for _, s := range added {
			output.Say("  " + s)
		}
		if len(linked) > 0 {
			output.Say(fmt.Sprintf("Already linked: %d", len(linked)))
		}
		for _, s := range linked {
			output.Say("  " + s)
		}
	}
	if stop() {
		output.Warn("Interrupted. Repeat the original " + output.ErrorCode("add") + " command to continue.")
	}
}
