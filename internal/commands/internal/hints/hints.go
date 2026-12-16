// Package hints builds shared CLI suggestions for file commands.
package hints

import (
	"strings"

	"stowaway/internal/commands/internal/execution"
	"stowaway/internal/commands/internal/output"
	"stowaway/internal/selection"
)

func PathArg(value string) string {
	if !execution.ExplicitPath(value) && !strings.HasPrefix(value, "-") {
		value = "./" + value
	}
	return output.Arg(value)
}

func Status(path string) string {
	return "stowaway status " + output.Arg(path)
}

func Start(hasDefaults bool) string {
	const example = "share a specific ignored file\nExample\nstowaway .env"
	if !hasDefaults {
		return "To " + example
	}
	return "See which files Stowaway can share automatically\nstowaway init --dry-run" +
		"\nSet up integrations and share them\nstowaway init\nOr " + example
}

// A leading dash is valid after -- for a path, but -s rejects it even when quoted.
func Link(lead, explicitStore string) string {
	if explicitStore == "" {
		return lead + "\nstowaway"
	}
	if strings.HasPrefix(explicitStore, "-") {
		return "Rename this store without a leading dash before using it with stowaway -s."
	}
	return lead + "\nstowaway -s " + output.Arg(explicitStore)
}

func Conflict(path, store string) string {
	return "Local and shared versions differ. Both were kept.\n" + Local(path, store)
}

const External = "External links may belong to another tool. To replace them, add --replace-symlinks to --use-shared or --use-local. Preview with --dry-run."
const BrokenExternal = "The external target is missing. Restore it or fix the link. Stowaway will leave it in place."
const OutsideRules = "Check your project's ignore rules or use --force once for untracked paths."

func Broken(path, store string) string {
	suffix := ""
	if store != "" {
		suffix = " -s " + output.Arg(store)
	}
	if path != "" {
		return "The shared file is gone. Remove this broken link with\nstowaway --prune" + suffix + " " + PathArg(path)
	}
	return "Remove broken Stowaway links and restore missing files with\nstowaway --prune" + suffix
}

// An empty path represents a group. Never turn a group hint into a
// copyable command that silently overwrites every file in the subtree.
func Local(path, store string) string {
	if strings.HasPrefix(store, "-") {
		return "Rename the store without a leading dash before selecting it."
	}
	suffix := ""
	if store != "" {
		suffix = " -s " + output.Arg(store)
	}
	if path == "" {
		return "Local files stay private. Compare versions before choosing a file (may show secrets)\nstowaway diff" + suffix
	}
	if selection.HasGlob(path) {
		suffix += " --literal"
	}
	share := "stowaway" + suffix
	use := func(flag string) string {
		if strings.HasPrefix(path, "-") {
			return share + " " + flag + " " + output.Arg(path)
		}
		return share + " " + PathArg(path) + " " + flag
	}
	return "No action needed to keep the local copy.\nCompare versions (may reveal secrets)\nstowaway diff" + suffix + " " + output.Arg(path) +
		"\nDiscard local edits and use the shared version\n" + use("--use-shared") +
		"\nReplace the shared version in every linked copy\n" + use("--use-local") +
		"\nAdd --dry-run before the path to preview changes."
}
