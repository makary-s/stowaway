package batch

import (
	"fmt"
	"strings"

	"stowaway/internal/commands/internal/output"
)

type Description struct {
	Title, Hint string
	Unchanged   bool
}

// FailureText receives the unquoted path relative to the invocation directory.
// An empty string keeps the original error message.
type FailureText func(path string, err error) string

func (batch results[R]) report(scope, command string, describe func(R) Description, describeFailure FailureText) {
	problems := make([]string, len(batch.failures))
	for i, f := range batch.failures {
		path := output.ScopedPath(scope, f.key)
		var message string
		if describeFailure != nil {
			message = describeFailure(path, f.err)
		}
		if message == "" {
			message = f.err.Error()
		}
		problems[i] = output.ErrorCode(path) + ": " + message
	}
	output.Failures("Failed to "+command, problems)
	changed, unchanged := 0, 0
	for _, result := range batch.order {
		d := describe(result)
		paths := output.ScopedPaths(scope, batch.groups[result])
		marker := output.SuccessMarker
		if d.Unchanged {
			marker = output.NeutralMarker
			unchanged += len(paths)
		} else {
			changed += len(paths)
		}
		output.Group(d.Title, paths, marker)
		output.Hint(d.Hint)
	}
	if output.Interactive() && len(batch.order)+len(problems) > 1 {
		output.Detail(fmt.Sprintf("\nChanged %d · Unchanged %d · Failed %d", changed, unchanged, len(problems)))
	}
}

func interrupted(command string) {
	output.Warn("Interrupted during " + command + ". To check what remains, run\nstowaway status")
}

func empty(command string) {
	output.Say("Nothing to " + command + " in this directory.")
	if command == "sync" {
		output.Hint("Check the store and directory with\nstowaway status")
	}
}

func mixedStores(connected []string) error {
	return fmt.Errorf("Several stores are in use under this directory: %s. Retry in a directory using one store. To locate links, run\nstowaway status", strings.Join(connected, ", "))
}

func otherStore(current, selected string) error {
	return fmt.Errorf("Current links use %s. To redirect them to %s, see\nstowaway storage switch --help", current, selected)
}
