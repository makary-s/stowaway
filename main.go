package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"stowaway/internal/core"
	"strings"
)

var version = "dev"

func main() { os.Exit(run(os.Args[1:])) }
func run(args []string) int {
	if len(args) > 0 && args[0] == "completion" && (len(args) < 2 || args[1] != "--help" && args[1] != "-h") {
		return completion(args[1:])
	}
	var q core.Request
	var verbose, quiet, issues, worktrees bool
	jsonOut, literal := false, false
	for _, arg := range args {
		if !literal && strings.HasPrefix(arg, "-") {
			if token, ok := strings.CutPrefix(arg, "--expect="); ok {
				if token == "" || q.Expect != "" {
					return usageError("expected one nonempty --expect=TOKEN")
				}
				q.Expect = token
				continue
			}
			if strings.HasPrefix(arg, "--store=") {
				q.Store = strings.TrimPrefix(arg, "--store=")
				if q.Store == "" {
					return usageError("expected --store=NAME")
				}
				continue
			}
			if strings.HasPrefix(arg, "--sync=") {
				q.Sync = strings.TrimPrefix(arg, "--sync=")
				if q.Sync == "" {
					return usageError("expected --sync=manual, safe or auto")
				}
				continue
			}
			switch arg {
			case "-v", "--verbose":
				verbose = true
			case "-q", "--quiet":
				quiet = true
			case "--issues":
				issues = true
			case "-w", "--worktrees":
				worktrees = true
			case "--stat":
				q.Stat = true
			case "--editor":
				q.Editor = true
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
				return printHelp(q.Verb, q.Paths)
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
				return usageError("unknown flag " + arg)
			}
		} else if q.Verb == "" {
			q.Verb = arg
		} else {
			q.Paths = append(q.Paths, arg)
		}
	}
	if q.Verb == "help" {
		if len(q.Paths) == 0 {
			return printHelp("", nil)
		}
		return printHelp(q.Paths[0], q.Paths[1:])
	}
	if q.Verb == "" {
		q.Verb = "status"
	}
	if (quiet && verbose) || (jsonOut && (quiet || verbose)) {
		return usageError("choose one of --quiet, --verbose and --json")
	}
	if (issues || worktrees) && (q.Verb != "status" || q.Editor) {
		return usageError("--issues and --worktrees require status")
	}
	if q.Stat && (q.Verb != "diff" || q.Editor) {
		return usageError("--stat requires diff")
	}
	if (q.Verb == "event" || q.Verb == "editor") && (verbose || quiet) {
		return usageError("unsupported event output option")
	}
	q.RelativeDiff = !jsonOut
	q.ExplicitFile = !worktrees && !q.Editor && q.Expect == "" && len(q.Paths) == 1 && (q.Literal || !strings.ContainsAny(q.Paths[0], "*?["))
	if q.Editor && (!jsonOut || q.Verb != "status" && q.Verb != "diff") {
		return usageError("--editor requires status or diff with --json")
	}
	if q.Expect != "" && (q.Verb == "event" || q.Verb == "editor" || q.Verb == "config") {
		return usageError("--expect requires a file operation")
	}
	if q.Verb == "link" && len(q.Paths) > 0 && q.Paths[0] == "off" {
		fmt.Fprintln(os.Stderr, "Warning: unknown or unavailable worktrees may be left with broken links. Use pull or doctor --fix there.")
	}
	cwd, err := os.Getwd()
	if err == nil && worktrees {
		return runWorktrees(cwd, q, jsonOut, issues, quiet, verbose)
	}
	if q.Verb == "editor" {
		if err != nil || !jsonOut || q.DryRun || len(q.Paths) < 1 || (q.Paths[0] != "enter" && q.Paths[0] != "notify") {
			return 2
		}
		if json.NewEncoder(os.Stdout).Encode(core.Editor(cwd, q.Paths[0], q.Paths[1:])) != nil {
			return 2
		}
		return 0
	}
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
		var cfg, before core.Setting
		if !jsonOut && (len(q.Paths) == 2 || q.Unset) {
			before, _ = core.Settings(cwd, core.Request{Global: q.Global})
		}
		cfg, err = core.Settings(cwd, q)
		if err == nil {
			if (len(q.Paths) == 2 || q.Unset) && cfg.Mode != "manual" {
				fmt.Fprintln(os.Stderr, "Automatic updates can change files on disk. Saving an older editor buffer can reintroduce old values.")
			}
			if jsonOut {
				if json.NewEncoder(os.Stdout).Encode(cfg) != nil {
					return 2
				}
			} else if !quiet {
				printSetting(before, cfg)
			}
			return 0
		}
	}
	if q.Verb == "link" && len(q.Paths) > 0 && q.Paths[0] == "off" {
		fmt.Fprintln(os.Stderr, core.Availability(cwd))
	}
	if q.Verb == "init" && q.Sync != "" && q.Sync != "manual" && !q.DryRun {
		fmt.Fprintln(os.Stderr, "Automatic updates can change files on disk. Saving an older editor buffer can reintroduce old values.")
	}
	var deliveries []core.Delivery
	var results []core.Result
	if err == nil {
		results, deliveries, err = core.Execute(cwd, q)
	}
	if issues {
		results = slices.DeleteFunc(results, func(r core.Result) bool { return !r.Issue() })
	}
	code := 0
	report := map[string]any{"schemaVersion": 2, "deliveries": deliveries, "results": results, "dryRun": q.DryRun}
	if err != nil {
		code = 2
		report["error"] = err.Error()
		if !jsonOut {
			printError(q, err)
		}
	}
	for _, r := range results {
		if r.Error != "" {
			code = 1
		}
	}
	if !jsonOut && (err == nil || len(results) > 0) {
		if quiet {
			printFailures(results, deliveries)
		} else if q.Verb == "status" {
			printStatus(cwd, q, results, issues, verbose)
		} else if q.Verb == "diff" {
			for _, r := range results {
				if r.Error != "" {
					printFailure(r)
				} else {
					printDiff(r.Diff)
				}
			}
		} else {
			printResults(q, results, deliveries, verbose)
		}
	}
	if jsonOut {
		if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
			return 2
		}
	}
	return code
}
