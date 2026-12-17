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
				fmt.Println(`Stowaway v2 shares ignored files between working copies.
Usage: stowaway [command] [options] [paths...]
Without a command, pull managed paths in the current subtree.

Set up and inspect
  init [--sync=MODE]        Discover ignored files, including .worktreeinclude matches
  add PATH...               Publish new files or whole directories as copies
  status [PATH...]          Compare local files with the shared versions
  diff [PATH...]            Show differences locally (may include secrets)
  store NAME                Set the default store for this project

Sync copies
  pull [--update-only]      Receive changes, optionally skipping missing paths
  push [--use-local]        Publish changes. --use-local overrides incoming edits
  restore PATH...           Replace local data with the shared version
  forget PATH...            Stop sharing, keeping the local file
  doctor [--fix]            Diagnose state or repair recognized obsolete links

Manage links
  link on PATH...           Share live edits across worktrees
  link off PATH... --yes    Return to copies. Offline links can break
  link pause PATH...        Keep a separate copy here
  link resume PATH...       Reconnect. Resolve differences with --use-local or
                            --use-shared. Choosing local changes the shared file
  Use --all instead of paths for restore, forget, link on or link off.

Automatic updates
  config [sync]             Show the effective mode and its source
  config [--global] sync MODE
                            manual, safe (default) or auto. Changes apply later
  config --unset sync       Inherit the global mode
  event enter|notify        Run the optional entry or read-only notification hook

File options
  --dry-run   Preview operations          --json        Machine-readable output
  --store=NAME  Select a store            --literal     Disable glob matching
  --force     Bypass ignore rules only    --            End option parsing

Examples
  stowaway add 'services/*/.env' --dry-run
  stowaway push .env
  stowaway link pause .env`)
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
