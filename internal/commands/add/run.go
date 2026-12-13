package add

import (
	"fmt"
	"os"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/worktree"
)

func run(p *worktree.Tree, keys []string, selected string, force bool, problems []string, stop func() bool) (int, error) {
	store, err := batch.Store(p, selected, true)
	if err != nil {
		return 2, err
	}
	var plans, conflicts []addPlan
	replaced := map[string]bool{}
	for _, key := range keys {
		if stop() {
			break
		}
		a, err := inspectAdd(p, store, key)
		if err != nil {
			problems = append(problems, output.ErrorCode(a.display)+": "+err.Error())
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
			problems = append(problems, output.ErrorCode(a.display)+": "+err.Error())
			continue
		}
		if a.link != "" || a.action == "overwrite" {
			conflicts = append(conflicts, a)
		}
	}
	if !stop() && (len(problems) > 0 || (!force && len(conflicts) > 0)) {
		return reportAdd(problems, conflicts)
	}
	var added, linked []string
	for _, a := range plans {
		if stop() {
			break
		}
		changed := a.action != "linked" || p.Storage.Removed(store, a.key) || p.Storage.Detached(a.key)
		if err = a.apply(p, store, replaced); err != nil {
			break
		}
		if changed {
			added = append(added, a.display)
		} else {
			linked = append(linked, a.display)
		}
	}
	if output.Terminal(os.Stdout) {
		if len(added) > 0 {
			output.PrintGroup("Added to "+store, added, false)
			if err == nil && !stop() {
				command := "stowaway sync"
				if store != p.Storage.DefaultStore() {
					command += " -s " + output.Arg(store)
				}
				output.Hint("To share edits in another working copy, run\n" + command)
			}
		}
		output.WriteGroup(os.Stdout, "Already linked", linked, output.NeutralMarker)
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
	if err != nil {
		return 2, err
	}
	return 0, nil
}
