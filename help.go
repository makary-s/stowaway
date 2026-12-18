package main

import (
	"fmt"
	"strings"
)

type helpRow struct{ label, description string }

func helpSection(title string, rows []helpRow) {
	fmt.Println("\n" + style(title, "1"))
	width := 0
	for _, row := range rows {
		width = max(width, len(row.label))
	}
	for _, row := range rows {
		fmt.Printf("  %s%s  %s\n", style(row.label, "36"), strings.Repeat(" ", width-len(row.label)), row.description)
	}
}

func printHelp(verb string, paths []string) int {
	if verb == "link" && len(paths) > 0 {
		verb += " " + paths[0]
	}

	preview := helpRow{"--dry-run", "Preview changes without writing files"}
	store := helpRow{"--store=NAME", "Select a store for this command"}
	json := helpRow{"--json", "Print machine-readable JSON"}
	all := helpRow{"--all", "Select every managed path here and below instead of paths"}
	files := []helpRow{
		store,
		{"--force", "Bypass ignore rules once. Tracked paths stay protected"},
		{"--literal", "Treat paths as names instead of glob patterns"},
		{"--", "End options before a name starting with a dash"},
	}

	var usage, summary string
	var options, examples []helpRow
	switch verb {
	case "", "help":
		fmt.Println(style("Stowaway", "1") + " · Share ignored files across local worktrees and clones")
		fmt.Println("Copies keep edits local until you push. Links share edits immediately.")
		helpSection("Get started", []helpRow{
			{"stowaway init --dry-run", "Preview what would be shared and restored"},
			{"stowaway add .env", "Share just this file from the first worktree"},
			{"stowaway pull .env", "Get a copy in another worktree"},
			{"stowaway", "Show local status without changing files"},
		})
		helpSection("Files", []helpRow{
			{"init", "Receive managed paths and share new matches"},
			{"add", "Share selected files or whole directories"},
			{"status", "See which paths have local or incoming changes"},
			{"diff", "Compare versions privately. Output can contain secrets"},
			{"push", "Publish local edits and try delivery to known worktrees"},
			{"pull", "Receive changes and restore missing paths"},
			{"restore", "Discard local edits and take the shared version"},
			{"forget", "Remove shared data and keep the local copy"},
		})
		helpSection("Worktrees", []helpRow{
			{"link", "Turn live sharing on or off, pause it here or resume"},
			{"config", "Choose when this worktree receives updates"},
			{"store", "Set the default store for this project"},
			{"doctor", "Diagnose problems and repair recognized broken links"},
			{"completion", "Generate Bash or Zsh completions"},
			{"event", "Run an entry check or get a read-only notice"},
		})
		helpSection("Options", []helpRow{{"-w, --worktrees", "Compare known worktrees with status"}, {"-q, --quiet", "Only report failures"}, {"-v, --verbose", "Include details"}, preview, store, json, {"-h, --help", "Show help"}, {"--version", "Show the installed version"}})
		fmt.Println("\nRun " + style("stowaway <command> --help", "36") + " for options and examples.")
		return 0
	case "completion":
		fmt.Println("After shell initialization, load one script:\n  stowaway completion bash > ~/.stowaway.bash && source ~/.stowaway.bash\n  source <(stowaway completion zsh)  # after compinit")
		return 0
	case "init":
		usage = "init [--sync=MODE]"
		summary = `Receive managed paths and share new ignored matches here and below.
Check .env, .env.local, .env.*.local and the project's .worktreeinclude.
Review the preview for secrets and entire folders before sharing.`
		options = []helpRow{{"--sync=MODE", "Set manual, safe or auto for this whole worktree"}, store}
		examples = []helpRow{{"stowaway init --dry-run", "Review additions and incoming files"}}
	case "add":
		usage = "add <path>..."
		summary = `Save new ignored files or directories in the local store as copies.
Each selected directory is one unit, including its empty folders.
Quote globs to let Stowaway expand them inside this subtree.`
		examples = []helpRow{{"stowaway add 'services/*/.env' --dry-run", "Review matches first"}}
	case "status":
		usage = "status [path...]"
		options = []helpRow{{"-w, --worktrees", "Inspect known worktrees without mounting them"}, {"--issues", "Only show paths requiring attention"}}
		examples = []helpRow{{"stowaway status .env -w", "Compare this file across worktrees"}}
		summary = `Compare local and shared versions without changing files.
With no paths, check this directory and its descendants.
Use one exact path to see actions and compare a foreign link's target.
Running stowaway alone shows status without reading external targets.`
	case "diff":
		usage = "diff [path...]"
		options = []helpRow{{"--stat", "Only print change counts and file names"}}
		summary = `Compare the shared version (-) with your local version (+).
Files can reveal secrets in both versions, including in JSON.
Directories show added, removed and changed paths here and below.`
	case "push":
		usage = "push [path...]"
		summary = `Publish edited copies, then try delivery to known worktrees.
With no paths, check every managed path here and below.
A failed delivery leaves a successful publication in place.
For a foreign link, --use-local with one exact path publishes the external
file to all active links and reconnects here. Review the target first.
A directory push includes deleted children. Review the preview first.`
		options = []helpRow{{"--use-local", "Overwrite incoming changes with the full local version"}}
		examples = []helpRow{{"stowaway push .env", "Retry delivery to auto peers after a missed push"}}
	case "pull":
		usage = "pull [path...]"
		summary = `Receive shared changes and restore missing paths. Preserve local edits.
With no paths, pull everything managed here and below.
A foreign link needs one exact path and matching contents and permissions.`
		options = []helpRow{{"--update-only", "Leave missing paths missing"}}
	case "restore":
		usage = "restore (<path>... | --all)"
		summary = `Replace local copies with shared versions, even after a conflict.
Private files and unpublished edits at selected paths can be lost.
For a foreign link, name one path to reconnect and keep its external file.
Inspect stowaway diff privately before choosing this version.`
		options = []helpRow{all}
	case "forget":
		usage = "forget (<path>... | --all)"
		summary = `Stop sharing selected paths and keep their content in this worktree.
This deletes the shared version and can break links elsewhere.
To keep publishing independent copies, use link off instead.`
		options = []helpRow{all}
	case "doctor":
		usage = "doctor [path...]"
		summary = `Inspect bindings and links here and below without changing files.
After link off, a missed worktree can still point to a retired target.`
		options = []helpRow{{"--fix", "Repair only links verified against a retired target"}}
		examples = []helpRow{{"stowaway doctor --fix --dry-run", "Preview repairs across this subtree"}}
	case "store":
		usage = "store <name>"
		summary = `Set the project default for paths without an existing binding.
Existing connections keep their store. To select a store just once,
use --store=NAME on a file command.`
	case "event":
		usage = "event (notify | enter)"
		summary = `Show counts without revealing paths or file contents.
Notify only reads state. Enter can receive updates in an already
connected worktree set to auto. Leave creation events to trusted hooks.`

	case "config":
		usage = "config [--global] [sync [MODE]]\n  stowaway config --unset sync"
		summary = `Show the effective receiving mode and its source, or set a mode.
Local settings override the global setting for this entire worktree.
Changes apply to future operations. Reload externally updated files
before saving an older editor buffer.`
		options = []helpRow{
			{"--global", "Read or set the fallback for all your worktrees"},
			{"--unset", "Remove this worktree's override and inherit the fallback"},
		}
	case "link":
		fmt.Println("Share one live file or directory across worktrees, even in manual mode.")
		helpSection("Commands", []helpRow{
			{"on", "Switch synchronized copies to live links"},
			{"off", "Return to independent copies in this store"},
			{"pause", "Detach a link here for a local experiment"},
			{"resume", "End the local pause and check what changed"},
		})
		fmt.Println("\nRun " + style("stowaway link <command> --help", "36") + " for options and safety details.")
		return 0
	case "link on":
		usage = "link on (<path>... | --all)"
		summary = `Switch synchronized copies to live links for this project and store.
Edits through any active link immediately affect all other links.
Use pull in worktrees that missed the switch.`
		options = []helpRow{all}
	case "link off":
		usage = "link off (<path>... | --all) (--dry-run | --yes)"
		summary = `Return to independent copies and retire the shared link target.
Check peer availability first. Offline worktrees can have broken links.
Run pull or doctor --fix there when they return.`
		options = []helpRow{all,
			{"--yes", "Confirm the switch despite possible broken links"},
			{"--use-shared", "Keep the live version after an interrupted switch"},
		}
	case "link pause":
		usage = "link pause <path>..."
		summary = `Replace an active link with a private copy in this worktree.
Push, pull and init leave the paused path alone. Review your edits with
diff before running link resume.`
	case "link resume":
		usage = "link resume <path>... [--use-local | --use-shared]"
		summary = `End the pause here. If the live version differs, choose one side.
If sharing switched back to copies, your local edits stay local.`
		options = []helpRow{
			{"--use-local", "Replace live content for everyone with your experiment"},
			{"--use-shared", "Discard the experiment and reconnect to the live version"},
		}
	default:
		fmt.Printf("Unknown command %q. Run stowaway --help.\n", verb)
		return 2
	}

	fmt.Println(summary)
	fmt.Println("\n" + style("Usage", "1") + "\n  " + style("stowaway "+usage, "36"))
	if verb == "status" {
		helpSection("Copy states", []helpRow{
			{"modified", "Local edits. Review with diff before pushing"},
			{"outdated", "Incoming changes. Run pull to receive them"},
			{"conflict", "Both sides changed. Inspect both before choosing"},
			{"private", "No trusted base. The existing file stays private"},
			{"missing", "Run pull to restore the path"},
		})
	}
	if verb == "config" || verb == "init" {
		helpSection("Receiving modes", []helpRow{
			{"manual", "Wait for a manual pull"},
			{"safe", "Update existing clean copies on publication (default)"},
			{"auto", "Also receive missing paths and try clean text merges"},
		})
	}
	if len(examples) > 0 {
		helpSection("Example", examples)
	}
	switch verb {
	case "config", "event":
	case "init", "store":
		options = append(options, preview)
	case "status", "diff":
		options = append(options, files...)
	default:
		options = append(options, preview)
		options = append(options, files...)
	}
	if verb != "event" {
		options = append(options, helpRow{"-q, --quiet", "Only report failures"}, helpRow{"-v, --verbose", "Include details"})
	}
	helpSection("Options", append(options, json))
	return 0
}
