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
			if strings.HasPrefix(arg, "--sync=") {
				q.Sync = strings.TrimPrefix(arg, "--sync=")
				if q.Sync == "" {
					return 2
				}
				continue
			}
			switch arg {
			case "--global":
				q.Global = true
			case "--unset":
				q.Unset = true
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
				fmt.Println("stowaway [pull|push|status|diff|add|restore|init|event enter/notify|config sync|store NAME|forget|doctor|link on/off/pause/resume] [paths...]\n  --store=NAME  --literal  --dry-run  --json  --force (ignore only)\n  push --use-local     publish despite incoming changes\n  restore PATH|--all   replace local files with shared versions\n  pull --update-only   skip missing files")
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
	if q.Verb == "event" {
		if err != nil || q.DryRun || !(len(q.Paths) == 1 && (q.Paths[0] == "enter" || q.Paths[0] == "notify") || len(q.Paths) == 3 && q.Paths[0] == "create") {
			return 2
		}
		n := core.Event(cwd, q.Paths[0], q.Paths[1:]...)
		if jsonOut {
			if json.NewEncoder(os.Stdout).Encode(n) != nil {
				return 2
			}
			return 0
		}
		if n.Modified > 0 {
			fmt.Printf("Stowaway: %d unpublished changes. Run stowaway status.\n", n.Modified)
		}
		if n.Conflicts > 0 {
			fmt.Printf("Stowaway: %d conflicts or private files. Run stowaway status and inspect stowaway diff locally.\n", n.Conflicts)
		}
		if n.Unavailable > 0 {
			fmt.Printf("Stowaway: %d updates unavailable or pending. Run stowaway doctor or stowaway pull.\n", n.Unavailable)
		}
		return 0
	}
	if q.Verb == "config" && err == nil {
		var cfg core.Setting
		cfg, err = core.Settings(cwd, q)
		if err == nil {
			if len(q.Paths) == 2 || q.Unset {
				fmt.Fprintln(os.Stderr, "Automatic updates can change files on disk. Saving an older editor buffer can reintroduce old values.")
			}
			if jsonOut {
				if json.NewEncoder(os.Stdout).Encode(cfg) != nil {
					return 2
				}
			} else {
				fmt.Printf("sync %s (%s)\n", cfg.Mode, cfg.Source)
			}
			return 0
		}
	}
	if q.Verb == "link" && len(q.Paths) > 0 && q.Paths[0] == "off" {
		fmt.Fprintln(os.Stderr, core.Availability(cwd))
	}
	if q.Verb == "init" && q.Sync != "" && !q.DryRun {
		fmt.Fprintln(os.Stderr, "Automatic updates can change files on disk. Saving an older editor buffer can reintroduce old values.")
	}
	var deliveries []core.Delivery
	var results []core.Result
	if err == nil {
		results, deliveries, err = core.Execute(cwd, q)
	}
	code := 0
	report := map[string]any{"schemaVersion": 2, "deliveries": deliveries, "results": results, "dryRun": q.DryRun}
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
	if !jsonOut {
		for _, d := range deliveries {
			fmt.Printf("delivery %s %s %s %s %s %s\n", d.Root, d.Mode, d.Path, d.Status, d.Action, d.Error)
		}
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return 2
		}
	}
	return code
}
