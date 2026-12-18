package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/sys/unix"
	"stowaway/internal/core"
)

var color = func() bool {
	_, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	return err == nil && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}()

func style(text, code string) string {
	if !color || code == "" {
		return text
	}
	return "\033[" + code + "m" + text + "\033[0m"
}

func visible(s string) string {
	if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return strconv.Quote(s)
	}
	return s
}

func usageError(message string) int {
	fmt.Fprintln(os.Stderr, "Error:", visible(message))
	fmt.Fprintln(os.Stderr, "Run stowaway --help for commands and options.")
	return 2
}

func printError(q core.Request, err error) {
	if strings.HasPrefix(err.Error(), "unknown command") {
		usageError(err.Error())
		return
	}
	fmt.Fprintln(os.Stderr, "Error:", visible(err.Error()))
	fmt.Fprintf(os.Stderr, "Run stowaway %s --help for usage and examples.\n", visible(q.Verb))
}

type actionText struct{ preview, done string }

var actions = map[string]actionText{
	"reconnect":    {"reconnect to shared version", "reconnected"},
	"publish-link": {"publish to all active links and reconnect", "published and reconnected"},
	"add":          {"share", "shared"},
	"receive":      {"receive", "received"},
	"publish":      {"publish", "published"},
	"merged":       {"merge", "merged"},
	"verify":       {"unchanged", "unchanged"},
	"default":      {"set default", "default store"},
	"on":           {"link", "linked"},
	"off":          {"use copies", "using copies"},
	"pause":        {"pause", "paused"},
	"resume":       {"resume", "resumed"},
	"forget":       {"forget", "forgotten"},
	"repair":       {"repair", "repaired"},
	"pull":         {"link", "linked"},
	"restore":      {"restore", "restored"},
}

func outcome(r core.Result, preview bool) (label, code, detail string) {
	if r.Error != "" {
		detail = r.Error
		if r.Status != "" && r.Status != "blocked" {
			detail = r.Status + " · " + detail
		}
		return "failed", "31", detail
	}
	if a, ok := actions[r.Action]; ok {
		if preview {
			return a.preview, "36", ""
		}
		if r.Action == "verify" {
			return a.done, "2", ""
		}
		return a.done, "32", ""
	}
	switch r.Status {
	case "clean", "linked":
		code = "32"
	case "modified", "paused", "private":
		code = "33"
	case "outdated", "missing":
		code = "34"
	case "conflict", "broken", "forgotten", "blocked":
		code = "31"
	}
	if r.Action != "skip" {
		detail = r.Action
	}
	return r.Status, code, detail
}

func printRow(r core.Result, preview bool) {
	label, code, detail := outcome(r, preview)
	fmt.Printf("  %s  %s", style(fmt.Sprintf("%-13s", label), code), visible(display(r)))
	if r.Store != "" && r.Store != "default" {
		fmt.Print(style("  · "+visible(r.Store), "2"))
	}
	if detail != "" {
		fmt.Print("  · ", visible(detail))
	}
	fmt.Println()
	printDiff(r.Diff)
}
func printDiff(diff string) {
	for line := range strings.SplitSeq(strings.TrimSuffix(diff, "\n"), "\n") {
		if line == "" {
			continue
		}
		shade := ""
		switch line[0] {
		case '+':
			shade = "32"
		case '-':
			shade = "31"
		}
		if strings.IndexFunc(line, func(r rune) bool { return r != '\t' && !unicode.IsPrint(r) }) >= 0 {
			line = visible(line)
		}
		fmt.Println(style(line, shade))
	}
}

func printSetting(old, cfg core.Setting) {
	if old.Mode != "" {
		fmt.Printf("sync %s (%s) → %s (%s)\n", old.Mode, old.Source, cfg.Mode, cfg.Source)
	} else {
		fmt.Printf("sync %s (%s)\n", cfg.Mode, cfg.Source)
	}
	fmt.Println(map[string]string{"manual": "Receive copies only with pull.", "safe": "Publications update existing clean copies.", "auto": "Also restore missing items and try clean text merges."}[cfg.Mode])
}
func printFailure(r core.Result) {
	fmt.Fprintf(os.Stderr, "Error: %s · %s\n", visible(display(r)), visible(r.Error))
}
func printFailures(rows []core.Result, deliveries []core.Delivery) {
	for _, r := range rows {
		if r.Error != "" {
			printFailure(r)
		}
	}
	for _, d := range deliveries {
		if d.Error != "" {
			fmt.Fprint(os.Stderr, visible(d.Root), " ")
			printFailure(d.Result)
		}
	}
}

func printResults(q core.Request, rows []core.Result, deliveries []core.Delivery, verbose bool) {
	if q.DryRun {
		fmt.Println(style("Preview · No files changed", "1;36"))
	}
	if q.Verb == "init" {
		printInit(q, rows, verbose)
	} else if len(rows) == 0 {
		fmt.Println("No managed paths here. Try stowaway init --dry-run.")
	} else {
		if q.Verb == "link" {
			if q.Paths[0] == "resume" && q.UseLocal {
				fmt.Println("Resuming here can overwrite live content for everyone.")
			} else if q.Paths[0] == "on" || q.Paths[0] == "off" {
				fmt.Println("Link strategy · all worktrees using this store")
			} else {
				fmt.Println("Link change · this worktree only")
			}
		}
		unchanged := true
		for _, r := range rows {
			if r.Error != "" {
				unchanged = false
				printFailure(r)
				suggest(q, r)
				continue
			}
			if r.Action == "verify" || r.Status == "linked" && q.Verb == "pull" && r.Action == "pull" {
				if verbose {
					printRow(r, q.DryRun)
				}
				continue
			}
			unchanged = false
			if r.Status == "linked" && r.Action == "skip" && q.Verb == "push" {
				fmt.Println(visible(display(r)) + " · Edits are shared immediately. No push needed.")
			} else if r.Action == "skip" && r.Status == "modified" && q.Verb == "pull" {
				fmt.Println(visible(display(r)) + " · Local edits kept.")
			} else if !q.DryRun && (r.Action == "publish" || r.Action == "receive") {
				label := "Published"
				if r.Action == "receive" {
					label = "Received"
				}
				if q.Verb == "restore" {
					label = "Restored"
				}
				fmt.Println(style("✓", "32"), label, visible(display(r)))
			} else {
				printRow(r, q.DryRun)
			}
		}
		if unchanged {
			if q.Verb == "push" {
				fmt.Println("Nothing to publish.")
			} else {
				fmt.Println("Already up to date.")
			}
		}
	}
	printDeliveries(deliveries, verbose)
}

func printInit(q core.Request, rows []core.Result, verbose bool) {
	if len(rows) == 0 {
		fmt.Println("No files to share or receive here. Check .worktreeinclude or use stowaway add <path>.")
		return
	}
	groups := [4][]core.Result{}
	for _, r := range rows {
		i := 3
		if r.Error == "" {
			switch r.Action {
			case "add":
				i = 0
			case "receive", "repair", "pull":
				i = 1
			case "verify":
				i = 2
			}
		}
		groups[i] = append(groups[i], r)
	}
	titles := []string{"Shared", "Received", "Already managed", "Skipped"}
	if q.DryRun {
		titles = []string{"Will share", "Will receive", "Already managed", "Will skip"}
	}
	for i, items := range groups {
		if len(items) == 0 {
			continue
		}
		fmt.Printf("%s (%d)\n", titles[i], len(items))
		for _, r := range items {
			if verbose || i == 3 {
				printRow(r, q.DryRun)
			} else if q.DryRun {
				fmt.Println("  " + visible(display(r)))
			}
		}
	}
	if q.DryRun && len(groups[0])+len(groups[1]) > 0 {
		apply := "stowaway init" + storeFlag(q)
		if q.Sync != "" {
			apply += " --sync=" + q.Sync
		}
		fmt.Println("Apply with " + apply)
	}
}

func printDeliveries(ds []core.Delivery, verbose bool) {
	if len(ds) == 0 {
		return
	}
	groups := map[string][]core.Delivery{}
	var roots []string
	for _, d := range ds {
		if groups[d.Root] == nil {
			roots = append(roots, d.Root)
		}
		groups[d.Root] = append(groups[d.Root], d)
	}
	sort.Strings(roots)
	counts := [3]int{}
	var details []string
	home, _ := os.UserHomeDir()
	for _, root := range roots {
		group := groups[root]
		state := 0
		label := root
		if home != "" && strings.HasPrefix(root, home+"/") {
			label = "~" + root[len(home):]
		}
		for _, d := range group {
			msg := d.Action
			if d.Error != "" {
				state = 2
				msg = d.Error
				if d.Action == "registration" {
					msg = "registration failed · " + msg
				}
			} else if d.Action == "skip" {
				state = max(state, 1)
				msg = "skipped"
				if d.Status != "" {
					msg += " · " + d.Status
				}
			}
			if verbose || d.Error != "" || d.Action == "skip" && d.Mode != "manual" {
				details = append(details, fmt.Sprintf("  %s  %s  %s  %s", visible(label), d.Mode, visible(display(d.Result)), visible(msg)))
			}
		}
		counts[state]++
	}
	summary := []string{}
	for i, label := range []string{"successful", "with skips", "with errors"} {
		if counts[i] > 0 {
			summary = append(summary, fmt.Sprintf("%d %s", counts[i], label))
		}
	}
	fmt.Println("Delivery · " + strings.Join(summary, " · "))
	for _, line := range details {
		fmt.Println(line)
	}
}
