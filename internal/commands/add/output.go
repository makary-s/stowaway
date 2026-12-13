package add

import (
	"fmt"
	"path/filepath"
	"strings"

	"stowaway/internal/commands/internal/output"
)

func reportAdd(problems []string, conflicts []addPlan) (int, error) {
	output.Fail("Nothing added.")
	if len(problems) > 0 {
		output.Warn("\nBlocked even with --force:")
		for _, msg := range problems {
			output.Warn("  " + msg)
		}
	}
	if len(conflicts) == 0 {
		return 2, nil
	}
	if len(problems) > 0 {
		output.Warn("\nAfter resolving the blockers, --force would:")
	} else {
		output.Warn("\nWith --force:")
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
		base := strings.TrimSuffix(items[0].link, items[0].display)
		shared := filepath.IsAbs(base) && strings.HasSuffix(base, "/")
		for _, a := range items {
			shared = shared && a.link == base+a.display
		}
		for _, a := range items {
			output.Warn("  " + a.display)
			if a.link != "" {
				hasLinks = true
				if !shared {
					output.Warn("    From  " + output.ShortPath(a.link))
				}
			}
		}
		if shared {
			output.Warn("  From  " + output.ShortPath(base))
		}
	}
	first := conflicts[0]
	output.Warn("  To    " + output.ShortPath(strings.TrimSuffix(first.snap, first.display)))
	if hasLinks {
		output.Warn("\nWorking links will point to the snapshots. External source files stay in place.")
	}
	if !overwrite && len(problems) == 0 {
		output.Warn("No snapshots will be overwritten.")
	}
	return 2, nil
}
