package batch

import (
	"fmt"
	"strings"

	"stowaway/internal/commands/internal/output"
)

type Description struct {
	Title, Hint               string
	Unchanged, Issue, Preview bool
}

// FailureText receives the unquoted path relative to the invocation directory.
// An empty string keeps the original error message.
type FailureText func(path string, err error) string

func (batch results[R]) report(scope, command string, describe func(R, string) Description, describeFailure FailureText) {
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
		problems[i] = output.ErrorCode(path) + "\n" + message
	}
	output.Failures("Failed to "+command, problems)
	changed, unchanged := 0, 0
	preview := false
	for _, result := range batch.order {
		paths := output.ScopedPaths(scope, batch.groups[result])
		var path string
		if len(paths) == 1 {
			path = paths[0]
		}
		d := describe(result, path)
		marker := output.SuccessMarker
		if d.Unchanged {
			marker = output.NeutralMarker
			unchanged += len(paths)
		} else {
			changed += len(paths)
		}
		if d.Preview {
			preview = true
			marker = output.NeutralMarker
		}
		if d.Issue {
			marker = output.IssueMarker
		}
		output.Group(d.Title, paths, marker)
		output.Hint(d.Hint)
	}
	if output.Interactive() && len(batch.order)+len(problems) > 1 {
		label := "Changed"
		if preview {
			label = "Would change"
		}
		output.Detail(fmt.Sprintf("\n%s %d · Unchanged %d · Failed %d", label, changed, unchanged, len(problems)))
	}
}

func interrupted(command string) {
	output.Warn("Interrupted during " + command + ". To check what remains, run\nstowaway status")
}

func empty(command string) {
	output.Say("Nothing to " + command + " in this directory.")
	if command == "link" {
		output.Hint("Check the store and directory with\nstowaway status")
	}
}

func mixedStores(connected []string) error {
	return fmt.Errorf("Several stores are in use under this directory: %s. Retry in a directory using one store. To locate links, run\nstowaway status", strings.Join(connected, ", "))
}

func otherStore(current, selected string) error {
	return fmt.Errorf("Current links use %s. To redirect them to %s, see\nstowaway storage switch --help", current, selected)
}
