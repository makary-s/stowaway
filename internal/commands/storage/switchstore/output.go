package switchstore

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
)

func pathError(scope, key string, err error) error {
	return fmt.Errorf("%s: %w", output.ScopedPath(scope, key), err)
}

func problemLines(scope string, problems []switchProblem) []string {
	lines := make([]string, len(problems))
	for i, problem := range problems {
		line := pathError(scope, problem.key, problem.err).Error()
		switch problem.err {
		case errNotIgnored:
			line += ". Check the project’s ignore rules"
		case errMerged:
			line += ". Detach it before switching with\nstowaway drop --keep " + output.Arg(output.ScopedPath(scope, problem.key))
		case errMissing:
			line += ". Share it there first or choose another store"
		}
		lines[i] = line
	}
	return lines
}

func switchPaths(scope string, updates []switchPath) []string {
	paths := make([]string, len(updates))
	for i, item := range updates {
		paths[i] = output.ScopedPath(scope, item.key)
	}
	return paths
}

func reportStopped() {
	output.Warn("Interrupted before switching links.")
}

func reportBlocked(scope, target string, blockers []switchProblem) {
	output.Warn("Cannot switch to " + target + ". No links changed.")
	output.Failures("Blocked paths", problemLines(scope, blockers))
}

func reportMixed(scope, target string, stores map[string]bool, updates []switchPath) {
	output.Warn("Links here use different stores: " + strings.Join(slices.Sorted(maps.Keys(stores)), ", "))
	output.Failures("Would switch to "+target, switchPaths(scope, updates))
	output.Warn("To redirect all listed links, run\nstowaway storage switch --force " + output.Arg(target))
}

func noLinksError(target string) error {
	return errors.New("No links to switch. " + hints.Link("To restore shared files here, run", target))
}

func reportUnchanged(target string, hasLinks bool) {
	if hasLinks {
		output.Say("All links already use " + target + ".")
	} else {
		output.Say("No links to switch. Default storage: " + target)
	}
}

func reportSwitched(scope, target string, updates []switchPath) {
	output.Group("Switched to "+target, switchPaths(scope, updates), output.SuccessMarker)
}

func reportRollback(scope string, cause error, restored int, failures []switchProblem) {
	if len(failures) > 0 {
		if cause != nil {
			output.Warn("Switch interrupted: " + cause.Error())
		} else {
			output.Warn("Switch interrupted.")
		}
		output.Failures("Could not restore", problemLines(scope, failures))
		output.Warn("To inspect these paths, run\nstowaway status")
		return
	}
	if cause == nil {
		output.Warn(fmt.Sprintf("Switch interrupted. Restored %d links.", restored))
	}
}
