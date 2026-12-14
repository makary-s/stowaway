// Package hints builds shared CLI suggestions for file commands.
package hints

import (
	"strings"

	"stowaway/internal/commands/internal/output"
)

func Status(path string) string {
	return "stowaway status " + output.Arg(path)
}

func Start(hasDefaults bool) string {
	message := "Share a specific ignored file.\nExample\nstowaway link .env"
	if hasDefaults {
		message += "\nShare files and folders matching your settings\nstowaway link"
	}
	return message
}

// A leading dash is valid after -- for a path, but -s rejects it even when quoted.
func Link(lead, explicitStore string) string {
	if explicitStore == "" {
		return lead + "\nstowaway"
	}
	if strings.HasPrefix(explicitStore, "-") {
		return "Rename this store without a leading dash before using it with link -s."
	}
	return lead + "\nstowaway link -s " + output.Arg(explicitStore)
}

func Conflict(path, store string) string {
	return "Local and shared versions differ. Both were kept.\n" + Local(path, store)
}

const External = "External links may belong to another tool. To replace them, add --replace-symlinks to --use-shared or --use-local. Preview with --dry-run."
const BrokenExternal = "The external target is missing. Restore it or fix the link. Stowaway will leave it in place."
const OutsideRules = "Only ignored files can be shared. Check your project's ignore rules."

func Broken(path, store string) string {
	suffix := ""
	if store != "" {
		suffix = " -s " + output.Arg(store)
	}
	if path != "" {
		return "The shared file is gone. Remove this broken link with\nstowaway link --prune" + suffix + " " + output.Arg(path)
	}
	return "Remove broken Stowaway links and restore missing files with\nstowaway link --prune" + suffix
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
	if path != "" {
		suffix += " " + output.Arg(path)
	} else {
		suffix += " [file...]"
	}
	message := "No action needed to keep local files.\nCompare local and shared versions (may show secrets)\nstowaway diff" + suffix +
		"\nDiscard local edits and use shared versions\nstowaway link --use-shared" + suffix +
		"\nReplace shared contents in every linked copy\nstowaway link --use-local" + suffix
	if path == "" {
		message += "\nOmit paths for all shared files under this directory, or quote a glob."
	}
	return message + "\nPreview changes by adding --dry-run to stowaway link."
}
