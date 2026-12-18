package main

import (
	"fmt"
	"os"
	"path/filepath"
	"stowaway/internal/core"
	"strings"
)

func display(r core.Result) string {
	if r.DisplayPath != "" {
		return r.DisplayPath
	}
	return r.Path
}
func strategy(r core.Result) (string, string) {
	switch r.Status {
	case "linked":
		return "🔗", "live link"
	case "paused":
		return "Ⅱ", "paused link"
	case "foreign", "obsolete":
		return "🔗", r.Status + " link"
	case "broken":
		return "🔗", "broken link"
	case "blocked", "forgotten", "unmanaged":
		return "·", "unknown"
	}
	if r.IsLive() {
		return "🔗", "live link pending"
	}
	return "↔", "independent copy"
}
func printStatusRow(r core.Result) {
	icon, _ := strategy(r)
	label, code, detail := outcome(r, false)
	if r.Status == "foreign" || r.Status == "obsolete" || r.Status == "broken" {
		label = r.Status + " link"
		code = "33"
	}
	if r.ContentState != "" {
		detail = r.ContentState
	}
	if r.IsLive() && r.Status == "clean" {
		detail = "run pull to connect"
	}
	if r.Store != "" && r.Store != "default" {
		detail = strings.TrimSpace(detail + " " + r.Store)
	}
	fmt.Printf("  %s  %s  %s", icon, style(fmt.Sprintf("%-13s", label), code), visible(display(r)))
	if detail != "" {
		fmt.Print(" · ", visible(detail))
	}
	fmt.Println()
	if r.Target != "" && r.Status != "linked" {
		fmt.Println("      → " + visible(r.Target))
	}
}

func printStatus(cwd string, q core.Request, rows []core.Result, issues, verbose bool) {
	p, err := core.Discover(cwd, false)
	cfg := core.Setting{Mode: "unknown"}
	if err == nil {
		if c, e := core.Effective(p); e == nil {
			cfg = c
		} else {
			fmt.Fprintln(os.Stderr, visible(e.Error()))
		}
	}
	if issues && len(rows) == 0 {
		fmt.Println("No issues here.")
		return
	}
	if len(rows) == 0 {
		fmt.Println("No managed paths here. Preview ignored files with stowaway init --dry-run.")
		return
	}
	exact := len(q.Paths) == 1 && len(rows) == 1 && (q.Literal || !strings.ContainsAny(q.Paths[0], "*?["))
	if exact {
		detail(q, rows[0], cfg, p.MountID != "")
	} else {
		store := rows[0].Store
		counts := map[string]int{}
		for _, r := range rows {
			if r.Store != store {
				store = "multiple stores"
			}
			counts[r.Status]++
		}
		fmt.Printf("%s · %s · sync %s\n", style(visible(filepath.Base(cwd)), "1"), visible(store), cfg.Mode)
		for _, r := range rows {
			printStatusRow(r)
			if verbose {
				suggest(q, r)
			}
		}
		if len(rows) > 1 {
			unit := "managed"
			if issues {
				unit = "requiring attention"
			}
			fmt.Printf("\n%d %s", len(rows), unit)
			for _, key := range []string{"modified", "outdated", "missing", "conflict", "private", "paused", "broken", "foreign", "obsolete", "blocked"} {
				if n := counts[key]; n > 0 {
					label := map[string]string{"modified": "unpublished", "outdated": "incoming"}[key]
					if label == "" {
						label = key
					}
					fmt.Printf(" · %d %s", n, label)
				}
			}
			fmt.Println()
		}
		if counts["missing"]+counts["outdated"] > 0 {
			fmt.Println("Receive shared files with stowaway pull" + storeFlag(q) + ".")
		}
		for _, r := range rows {
			if r.Issue() && r.Status != "missing" && r.Status != "outdated" {
				fmt.Println("Inspect with " + command(q, "status", display(r)))
				break
			}
		}
	}
	if err == nil && core.HasOtherWorktrees(p) {
		fmt.Println(style("Run stowaway -w to inspect other worktrees.", "2"))
	}
}

func detail(q core.Request, r core.Result, cfg core.Setting, arc bool) {
	icon, kind := strategy(r)
	fmt.Println(style(visible(display(r)), "1"))
	if r.Error != "" {
		printFailure(r)
		return
	}
	if r.Status == "unmanaged" {
		vcs := "Git"
		if arc {
			vcs = "Arc"
		}
		fmt.Println("Not managed.")
		if !r.LocalExists {
			fmt.Println("No local or shared file here.")
			return
		}
		if !q.Force {
			fmt.Println("Ignored by " + vcs + ".")
		}
	} else {
		label := r.Status
		if r.External || r.Status == "obsolete" || r.Status == "broken" {
			label += " link"
			kind = "independent copy"
			if r.IsLive() {
				kind = "live link"
			}
		}
		fmt.Printf("  Strategy  %s %s\n  Store     %s\n  Status    %s", icon, kind, visible(r.Store), label)
		if r.ContentState != "" {
			fmt.Print(" · ", r.ContentState)
		}
		fmt.Println()
		if r.Target != "" {
			if r.Status == "linked" {
				fmt.Println("  Target   ", visible(r.Target))
			} else {
				fmt.Println("  Current  ", visible(r.Target))
				if r.Expected != "" {
					fmt.Println("  Expected ", visible(r.Expected))
				}
				if r.LinkContent != "" {
					fmt.Println("  Content  ", r.LinkContent)
				}
			}
		}
		if r.Status == "linked" {
			fmt.Println("Edits are shared immediately across active links. No push needed.")
		} else if !r.IsLive() {
			fmt.Printf("  Sync      %s (%s)\n", cfg.Mode, cfg.Source)
		}
		if r.Status == "paused" && !r.IsLive() {
			fmt.Println("Live sharing ended. Resume to keep your edits as a copy.")
		}
	}
	suggest(q, r)
}
func storeFlag(q core.Request) string {
	if q.Store != "" {
		return " --store=" + q.Store
	}
	return ""
}
func command(q core.Request, verb, path string) string {
	if visible(path) != path {
		return "stowaway " + verb + " --help"
	}
	prefix := "stowaway " + verb + storeFlag(q)
	if q.Force {
		prefix += " --force"
	}
	if strings.ContainsAny(path, "*?[") {
		prefix += " --literal"
	}
	if strings.HasPrefix(path, "-") {
		prefix += " --"
	}
	if strings.IndexFunc(path, func(c rune) bool {
		return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_./-", c)
	}) >= 0 {
		path = "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
	}
	return prefix + " " + path
}
func suggest(q core.Request, r core.Result) {
	hint := func(verb, why string) { fmt.Printf("  %s  %s\n", style(command(q, verb, display(r)), "36"), why) }
	if r.Error != "" && (r.Status == "conflict" || r.Status == "private" || r.Status == "outdated" || r.Status == "paused") {
		r.Error = ""
	}
	if versionChoice(q, r) {
		return
	}
	for _, a := range r.Actions() {
		switch a {
		case "compare":
			hint("diff", "Inspect differences privately")

		case "add":
			hint("add", "Share this item")
		case "push":
			if r.Status == "clean" {
				hint("push", "Retry delivery to auto worktrees")
			} else {
				hint("push", "Publish local edits")
			}
		case "restore":
			hint("restore", "Discard local edits and take the shared version")
		case "pull":
			hint("pull", "Receive the shared version")
		case "on":
			hint("link on", "Share future edits immediately")
		case "off":
			hint("link off --dry-run", "Preview switching everyone to copies")
		case "pause":
			hint("link pause", "Edit privately in this worktree")
		case "resume":
			if r.ContentState == "missing" {
				fmt.Println("  Recover the missing paused copy first.")
			} else {
				hint("link resume", "End the pause here")
			}
		case "forget":
			hint("forget --dry-run", "Preview deleting the shared version for everyone")
		}
	}
}
