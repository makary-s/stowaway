package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"stowaway/internal/core"
)

func runWorktrees(cwd string, q core.Request, jsonOut, issues, quiet, verbose bool) int {
	trees, err := core.Worktrees(cwd, q)
	code := 0
	var local []core.Result
	for i := range trees {
		t := &trees[i]
		if issues {
			t.Rows = slices.DeleteFunc(t.Rows, func(r core.Result) bool { return !r.Issue() })
		}
		if t.Current {
			local = t.Rows
			for _, r := range local {
				if r.Error != "" {
					code = 1
				}
			}
		}
	}
	if err != nil {
		code = 2
	}
	if jsonOut {
		reports := make([]any, 0, len(trees))
		for _, t := range trees {
			reports = append(reports, worktreeJSON(t))
		}
		report := map[string]any{"schemaVersion": 2, "results": local, "deliveries": []core.Delivery{}, "worktrees": reports, "dryRun": q.DryRun}
		if err != nil {
			report["error"] = err.Error()
		}
		if json.NewEncoder(os.Stdout).Encode(report) != nil {
			return 2
		}
	} else if err != nil {
		printError(q, err)
	} else {
		for _, t := range trees {
			printWorktree(t, issues, quiet, verbose)
		}
	}
	return code
}

func worktreeJSON(t core.WorktreeStatus) map[string]any {
	rows := make([]map[string]string, 0, len(t.Rows))
	for _, r := range t.Rows {
		strategy := "copy"
		if r.Status == "blocked" || r.Status == "unmanaged" || r.Status == "forgotten" {
			strategy = "unknown"
		} else if r.Status == "paused" {
			strategy = "paused"
		} else if r.IsLive() || r.Status == "broken" {
			strategy = "link"
		}
		row := map[string]string{"path": display(r), "store": r.Store, "strategy": strategy, "status": r.Status}
		if r.Target != "" {
			row["target"] = r.Target
		}
		if r.Expected != "" {
			row["expected"] = r.Expected
		}
		if r.ContentState != "" {
			row["content"] = r.ContentState
		}
		if r.Error != "" {
			row["error"] = r.Error
		}
		rows = append(rows, row)
	}
	out := map[string]any{"root": t.Root, "current": t.Current, "mode": t.Mode, "source": t.Source, "results": rows}
	if t.Problem != "" {
		out["error"] = t.Problem
	}
	return out
}

func printWorktree(t core.WorktreeStatus, issues, quiet, verbose bool) {
	root := visible(t.Directory)
	if root == "" {
		root = "Worktree cache"
	}
	if quiet {
		if t.Problem != "" {
			fmt.Fprintf(os.Stderr, "%s: %s\n", root, visible(t.Problem))
		}
		for _, r := range t.Rows {
			if r.Error != "" {
				fmt.Fprintf(os.Stderr, "%s: %s: %s\n", root, visible(display(r)), visible(r.Error))
			}
		}
		return
	}
	if t.Current {
		fmt.Print(style("current", "36"), " · ")
	}
	if t.Mode != "" {
		fmt.Print("sync ", visible(t.Mode))
		if verbose {
			fmt.Print(style(" ("+visible(t.Source)+")", "2"))
		}
		fmt.Print(" · ")
	}
	if t.Problem != "" {
		fmt.Print(style("Unavailable", "33"), " · ")
	}
	fmt.Println(style(root, "1"))
	if t.Problem != "" {
		fmt.Println("  " + visible(t.Problem))
	} else if len(t.Rows) == 0 {
		if issues {
			fmt.Println("  No issues.")
		} else {
			fmt.Println("  No managed paths here.")
		}
	}
	for _, r := range t.Rows {
		printStatusRow(r)
	}
}
