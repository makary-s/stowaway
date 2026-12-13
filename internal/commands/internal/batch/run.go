package batch

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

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
		return "", fmt.Errorf("Several stores are in use under this directory: %s. Retry in a directory using one store. To locate links, run\nstowaway status", strings.Join(connected, ", "))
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
		return "", fmt.Errorf("Current links use %s. To redirect them to %s, see\nstowaway storage switch --help", connected[0], selected)
	}
	return selected, nil
}

type Result struct {
	Title, Hint string
	Unchanged   bool
}

func Run(p *worktree.Tree, command string, keys []string, single bool, stop func() bool, update func(string) (Result, error)) (int, error) {
	groups := map[Result][]string{}
	var order []Result
	var problems []string
	changed, unchanged := 0, 0
	for _, candidate := range keys {
		if stop() {
			break
		}
		display := output.ScopedPath(p.Scope, candidate)
		result, err := update(candidate)
		if err != nil {
			message := strings.TrimSuffix(err.Error(), ": "+filepath.Join(p.Root, candidate))
			message = strings.TrimSuffix(message, ": "+candidate)
			problems = append(problems, output.ErrorCode(display)+": "+message)
			continue
		}
		if result.Title == "" {
			continue
		}
		if _, ok := groups[result]; !ok {
			order = append(order, result)
		}
		groups[result] = append(groups[result], display)
		if result.Unchanged {
			unchanged++
		} else {
			changed++
		}
	}
	output.PrintGroup("Failed to "+command, problems, true)
	for _, result := range order {
		marker := output.SuccessMarker
		if result.Unchanged {
			marker = output.NeutralMarker
		}
		output.WriteGroup(os.Stdout, result.Title, groups[result], marker)
		output.Hint(result.Hint)
	}
	if output.Terminal(os.Stdout) && len(order)+len(problems) > 1 {
		output.Detail(fmt.Sprintf("\nChanged %d · Unchanged %d · Failed %d", changed, unchanged, len(problems)))
	}
	if stop() {
		output.Warn("Interrupted during " + command + ". To check what remains, run\nstowaway status")
		return 0, nil
	}
	if len(problems) > 0 {
		if single {
			return 2, nil
		}
		return 1, nil
	}
	if len(groups) == 0 {
		output.Say("Nothing to " + command + " in this directory.")
		if command == "sync" {
			output.Hint("Check the store and directory with\nstowaway status")
		}
	}
	return 0, nil
}
