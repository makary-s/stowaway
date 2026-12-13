// Package hints builds shared CLI suggestions for file commands.
package hints

import (
	"strings"

	"stowaway/internal/commands/internal/output"
)

func Status(path string) string {
	return "stowaway status " + output.Arg(path)
}

// A leading dash is valid after -- for a path, but -s rejects it even when quoted.
func Sync(lead, explicitStore string) string {
	if explicitStore == "" {
		return lead + "\nstowaway sync"
	}
	if strings.HasPrefix(explicitStore, "-") {
		return "Rename this store without a leading dash before using it with sync -s."
	}
	return lead + "\nstowaway sync -s " + output.Arg(explicitStore)
}

func DifferentVersions(path, store string) string {
	arg := output.Arg(path)
	if strings.HasPrefix(store, "-") {
		return "Local and shared versions differ. Both are safe. Move the local file aside to reconnect with\nstowaway attach " + arg + "\nTo share your edits, first rename the store without a leading dash."
	}
	return "Local and shared versions differ. Both are safe.\n" +
		"To use the shared file, move the local file aside, then run\nstowaway attach " + arg +
		"\nTo preview replacing the shared file, run\nstowaway add -s " + output.Arg(store) + " " + arg
}
