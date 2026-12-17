package main

import (
	"encoding/json"
	"fmt"
	"os"
	"stowaway/internal/core"
	"strings"
)

var version = "dev"

func main() { os.Exit(run(os.Args[1:])) }
func run(args []string) int {
	var q core.Request
	jsonOut, literal := false, false
	for _, arg := range args {
		if !literal && strings.HasPrefix(arg, "-") {
			if strings.HasPrefix(arg, "--store=") {
				q.Store = strings.TrimPrefix(arg, "--store=")
				if q.Store == "" {
					return 2
				}
				continue
			}
			switch arg {
			case "--yes":
				q.Yes = true
			case "--use-shared":
				q.UseShared = true
			case "--fix":
				q.Fix = true
			case "--literal":
				q.Literal = true
			case "--":
				literal = true
			case "-h", "--help":
				fmt.Println("stowaway [pull|push|status|diff|add|restore|init|store NAME|forget|doctor|link on/off/pause/resume] [paths...]\n  --store=NAME  --literal  --dry-run  --json  --force (ignore only)\n  push --use-local     publish despite incoming changes\n  restore PATH|--all   replace local files with shared versions\n  pull --update-only   skip missing files")
				return 0
			case "--version":
				fmt.Println("stowaway", version)
				return 0
			case "--use-local":
				q.UseLocal = true
			case "--update-only":
				q.UpdateOnly = true
			case "--force":
				q.Force = true
			case "--all":
				q.All = true
			case "--dry-run":
				q.DryRun = true
			case "--json":
				jsonOut = true
			default:
				fmt.Fprintln(os.Stderr, "unknown flag:", arg)
				return 2
			}
		} else if q.Verb == "" {
			q.Verb = arg
		} else {
			q.Paths = append(q.Paths, arg)
		}
	}
	if q.Verb == "" {
		q.Verb = "pull"
	}
	if q.Verb == "link" && len(q.Paths) > 0 && q.Paths[0] == "off" {
		fmt.Fprintln(os.Stderr, "Warning: unknown or unavailable worktrees may be left with broken links. Use pull or doctor --fix there.")
	}
	cwd, err := os.Getwd()
	var results []core.Result
	if err == nil {
		results, err = core.Run(cwd, q)
	}
	code := 0
	report := map[string]any{"schemaVersion": 2, "results": results, "dryRun": q.DryRun}
	if err != nil {
		code = 2
		report["error"] = err.Error()
		if !jsonOut {
			fmt.Fprintln(os.Stderr, err)
		}
	}
	for _, r := range results {
		if r.Error != "" {
			code = 1
		}
		if !jsonOut {
			prefix := ""
			if q.DryRun {
				prefix = "preview "
			}
			fmt.Printf("%s%s  %s  %s  %s\n%s", prefix, r.Path, r.Status, r.Action, r.Error, r.Diff)
		}
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return 2
		}
	}
	return code
}
