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
		return "", fmt.Errorf("Multiple storages in this subtree: %s. Run from a narrower directory or use stowaway storage switch <name> --force.", strings.Join(connected, ", "))
	}
	if selected != "" && len(connected) > 0 && linking && connected[0] != selected {
		return "", fmt.Errorf("Current links use %s. To use %s, run stowaway storage switch %s first.", connected[0], selected, selected)
	}
	if selected == "" {
		selected = p.Storage.DefaultStore()
		if len(connected) > 0 {
			selected = connected[0]
		}
	}
	_, err = p.Storage.StoreDir(selected)
	return selected, err
}

type Result struct {
	Title     string
	Unchanged bool
}

func Run(p *worktree.Tree, command string, keys []string, single bool, stop func() bool, update func(string) (Result, error)) (int, error) {
	groups := map[Result][]string{}
	var order []Result
	var problems []string
	for _, candidate := range keys {
		if stop() {
			break
		}
		display := output.ScopedPath(p.Scope, candidate)
		result, err := update(candidate)
		if err != nil {
			message := strings.TrimSuffix(err.Error(), ": "+filepath.Join(p.Root, candidate))
			message = strings.TrimSuffix(message, ": "+candidate)
			problems = append(problems, display+": "+message)
			continue
		}
		if result.Title == "" {
			continue
		}
		if _, ok := groups[result]; !ok {
			order = append(order, result)
		}
		groups[result] = append(groups[result], display)
	}
	output.PrintGroup("Failed to "+command, problems, true)
	for _, result := range order {
		marker := output.SuccessMarker
		if result.Unchanged {
			marker = output.NeutralMarker
		}
		output.WriteGroup(os.Stdout, result.Title, groups[result], marker)
	}
	if stop() {
		output.Warn("Interrupted during " + command + ".")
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
	}
	return 0, nil
}
