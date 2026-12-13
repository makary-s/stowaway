package add

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"stowaway/internal/commands/internal/output"
)

func reportAdd(problems []string, conflicts []addPlan) (int, error) {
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
		return 2, nil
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
		base := strings.TrimSuffix(items[0].link, items[0].display)
		shared := filepath.IsAbs(base) && strings.HasSuffix(base, "/")
		for _, a := range items {
			shared = shared && a.link == base+a.display
		}
		for _, a := range items {
			fmt.Fprintln(os.Stderr, "  "+output.ErrorCode(a.display))
			if a.link != "" {
				hasLinks = true
				if !shared {
					fmt.Fprintln(os.Stderr, "    From  "+output.ShortPath(a.link))
				}
			}
		}
		if shared {
			fmt.Fprintln(os.Stderr, "  From  "+output.ShortPath(base))
		}
	}
	first := conflicts[0]
	fmt.Fprintln(os.Stderr, "  To    "+output.ShortPath(strings.TrimSuffix(first.snap, first.display)))
	if hasLinks {
		output.Problem("\nWorking links will point to the snapshots. External source files stay in place.")
	}
	if !overwrite && len(problems) == 0 {
		output.Warn("No snapshots will be overwritten.")
	}
	return 2, nil
}
