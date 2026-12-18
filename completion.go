package main

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"stowaway/internal/core"
)

const bashCompletion = `_stowaway_complete() {
    local value quoted i arg n=0 trim=
    local -a args
    COMPREPLY=()
    # Bash normally splits --name=value at the equals sign.
    for ((i=1; i<=COMP_CWORD; i++)); do
        arg=${COMP_WORDS[i]-}
        if [[ $arg == '=' && $n -gt 0 ]]; then
            args[n-1]=${args[n-1]}'='
            if (( i == COMP_CWORD )); then trim=${args[n-1]}; fi
        elif [[ ${COMP_WORDS[i-1]} == '=' && $n -gt 0 ]]; then
            if (( i == COMP_CWORD )); then trim=${args[n-1]}; fi
            args[n-1]=${args[n-1]}$arg
        else
            args[n]=$arg
            n=$((n+1))
        fi
    done
    while IFS= read -r value; do
        printf -v quoted '%q' "${value#"$trim"}"
        COMPREPLY[${#COMPREPLY[@]}]=$quoted
    done < <(command stowaway completion candidates "${args[@]}" 2>/dev/null)
}
complete -F _stowaway_complete stowaway
`

const zshCompletion = `_stowaway_complete() {
    local -a matches
    matches=("${(@f)$(command stowaway completion candidates "${words[@]:1:$((CURRENT-1))}" 2>/dev/null)}")
    [[ -n $matches[1] ]] && compadd -- "${matches[@]}"
}
compdef _stowaway_complete stowaway
`

func completion(args []string) int {
	if len(args) == 1 {
		switch args[0] {
		case "bash":
			fmt.Printf("%s", bashCompletion)
			return 0
		case "zsh":
			fmt.Printf("%s", zshCompletion)
			return 0
		}
	}
	if len(args) < 2 || args[0] != "candidates" {
		return usageError("expected completion bash or completion zsh")
	}
	ready := make(chan []string, 1)
	go func() { ready <- candidates(args[1:]) }()
	select {
	case words := <-ready:
		slices.Sort(words)
		for _, word := range slices.Compact(words) {
			if strings.IndexFunc(word, unicode.IsControl) < 0 {
				fmt.Println(word)
			}
		}
	case <-time.After(time.Second): // A slow provider must not block interactive input.
	}
	return 0
}

const completionCommands = "add completion config diff doctor event forget help init link pull push restore status store"
const linkCommands = "on off pause resume"

func candidates(words []string) []string {
	current := words[len(words)-1]
	var args []string
	var store string
	literal := false
	seen := map[string]bool{}
	for _, word := range words[:len(words)-1] {
		seen[word] = true
		if !literal && strings.HasPrefix(word, "-") {
			if word == "--" {
				literal = true
			}
			if name, ok := strings.CutPrefix(word, "--store="); ok {
				store = name
			}
			continue
		}
		args = append(args, word)
	}
	var verb string
	if len(args) > 0 {
		verb, args = args[0], args[1:]
	}
	if verb == "link" && len(args) > 0 {
		verb, args = args[0], args[1:]
	}
	cwd, _ := os.Getwd()
	var offered []string
	if !literal && strings.HasPrefix(current, "-") {
		flags := "--help -h"
		if !seen["--json"] && !seen["-q"] && !seen["--quiet"] && !seen["-v"] && !seen["--verbose"] {
			flags += " --json"
			if verb != "event" {
				flags += " -v --verbose -q --quiet"
			}
		}
		switch verb {
		case "":
			flags += " --version -w --worktrees --issues"
		case "completion", "help":
			flags = "--help -h"
		case "config":
			flags += " --global --unset"
		case "store":
			flags += " --dry-run"
		case "event", "link":
		default:
			if verb != "init" {
				flags += " --force --literal --"
			}
			if verb != "status" && verb != "diff" {
				flags += " --dry-run"
			}
			if strings.HasPrefix(current, "--store=") {
				for _, name := range core.Complete(cwd, "store", "", "") {
					offered = append(offered, "--store="+name)
				}
			} else if store == "" {
				flags += " --store="
			}
			switch verb {
			case "init":
				flags += " --sync=manual --sync=safe --sync=auto"
			case "status":
				flags += " -w --worktrees --issues"
			case "diff":
				flags += " --stat"
			case "push":
				flags += " --use-local"
			case "pull":
				flags += " --update-only"
			case "doctor":
				flags += " --fix"
			case "off":
				flags += " --yes --use-shared"
			case "resume":
				if !seen["--use-shared"] {
					flags += " --use-local"
				}
				if !seen["--use-local"] {
					flags += " --use-shared"
				}
			}
			if len(args) == 0 && (verb == "restore" || verb == "forget" || verb == "on" || verb == "off") {
				flags += " --all"
			}
		}
		offered = append(offered, strings.Fields(flags)...)
	} else {
		switch verb {
		case "":
			offered = strings.Fields(completionCommands)
		case "help":
			if len(args) == 0 {
				offered = strings.Fields(completionCommands)
			} else if len(args) == 1 && args[0] == "link" {
				offered = strings.Fields(linkCommands)
			}
		case "link":
			offered = strings.Fields(linkCommands)
		case "completion":
			if len(args) == 0 {
				offered = []string{"bash", "zsh"}
			}
		case "event":
			if len(args) == 0 {
				offered = []string{"enter", "notify"}
			}
		case "config":
			if len(args) == 0 {
				offered = []string{"sync"}
			} else if len(args) == 1 && args[0] == "sync" && !seen["--unset"] {
				offered = []string{"auto", "manual", "safe"}
			}
		case "store":
			if len(args) == 0 {
				offered = core.Complete(cwd, verb, "", "")
			}
		case "add", "push", "pull", "status", "diff", "doctor", "restore", "forget", "on", "off", "pause", "resume":
			if seen["--all"] {
				return nil
			}
			prefix := strings.TrimPrefix(current, "./")
			for _, name := range core.Complete(cwd, verb, store, prefix) {
				if !seen["--literal"] && strings.ContainsAny(name, "*?[") {
					continue
				}
				if strings.HasPrefix(current, "./") || !literal && strings.HasPrefix(name, "-") {
					name = "./" + name
				}
				offered = append(offered, name)
			}
		}
	}
	return slices.DeleteFunc(offered, func(s string) bool { return seen[s] || !strings.HasPrefix(s, current) })
}
