package main

import (
	"fmt"
	"os"
	"slices"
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
	"add":     {"share", "shared"},
	"receive": {"receive", "received"},
	"publish": {"publish", "published"},
	"merged":  {"merge", "merged"},
	"verify":  {"unchanged", "unchanged"},
	"default": {"set default", "default store"},
	"on":      {"link", "linked"},
	"off":     {"use copies", "using copies"},
	"pause":   {"pause", "paused"},
	"resume":  {"resume", "resumed"},
	"forget":  {"forget", "forgotten"},
	"repair":  {"repair", "repaired"},
	"pull":    {"link", "linked"},
	"restore": {"restore", "restored"},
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
	fmt.Printf("  %s  %s", style(fmt.Sprintf("%-13s", label), code), visible(r.Path))
	if r.Store != "" && r.Store != "default" {
		fmt.Print(style("  · "+visible(r.Store), "2"))
	}
	if detail != "" {
		fmt.Print("  · ", visible(detail))
	}
	fmt.Println()
	for line := range strings.SplitSeq(strings.TrimSuffix(r.Diff, "\n"), "\n") {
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
		fmt.Println(style(visible(line), shade))
	}
}

func printResults(q core.Request, rows []core.Result, deliveries []core.Delivery) {
	if q.DryRun {
		fmt.Println(style("Preview · No files changed", "1;36"))
	}
	if len(rows) == 0 && len(deliveries) == 0 {
		if q.Verb == "init" {
			fmt.Println("No files to share or receive here. Check .worktreeinclude or use stowaway add <path>.")
		} else {
			fmt.Println("No managed paths here. Try stowaway init --dry-run.")
		}
	}
	hints := []string{}
	for _, r := range rows {
		printRow(r, q.DryRun)
		if (r.Action != "skip" && r.Error == "") || q.Verb == "diff" || q.Verb == "doctor" {
			continue
		}
		var hint string
		switch r.Status {
		case "modified":
			hint = "Review local edits with stowaway diff <path> before publishing."
		case "outdated", "missing":
			if r.Error == "" || r.Status == "outdated" {
				hint = "Receive the shared version with stowaway pull <path>."
			}
		case "private", "conflict":
			hint = "Compare versions privately with stowaway diff <path> before choosing one."
		case "broken":
			hint = "Preview repairs with stowaway doctor --fix --dry-run."
		case "paused":
			hint = "Check how to reconnect with stowaway link resume --help."
		}
		if hint != "" && !slices.Contains(hints, hint) {
			hints = append(hints, hint)
		}
	}
	if len(hints) > 0 {
		fmt.Println()
		for _, hint := range hints {
			fmt.Println(style("→ ", "36") + hint)
		}
	}
	if len(deliveries) == 0 {
		return
	}
	if len(rows) > 0 {
		fmt.Println()
	}
	fmt.Println(style("Delivery", "1"))
	last := ""
	for _, d := range deliveries {
		if d.Root != last {
			last = d.Root
			fmt.Print(visible(last))
			if d.Mode != "" {
				fmt.Print(style("  · "+d.Mode, "2"))
			}
			fmt.Println()
		}
		r := d.Result
		if r.Action == "registration" {
			r.Path = "worktree registration"
		}
		if r.Action == "skip" && r.Error == "" {
			switch r.Status {
			case "":
				r.Status = "skipped"
			case "modified":
				r.Action = "local edits kept"
			case "missing":
				r.Action = "not restored"
			}
		}
		printRow(r, false)
	}
}
