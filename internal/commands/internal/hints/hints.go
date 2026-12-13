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
func Link(lead, explicitStore string) string {
	if explicitStore == "" {
		return lead + "\nstowaway link"
	}
	if strings.HasPrefix(explicitStore, "-") {
		return "Rename this store without a leading dash before using it with link -s."
	}
	return lead + "\nstowaway link -s " + output.Arg(explicitStore)
}

func Conflict(path, store string) string {
	suffix := " " + output.Arg(path)
	if strings.HasPrefix(store, "-") {
		return "Both versions were kept. Rename the store without a leading dash before selecting it."
	}
	if store != "" {
		suffix = " -s " + output.Arg(store) + suffix
	}
	return "Local and shared versions differ. Both were kept.\nCompare versions\nstowaway diff" + suffix +
		"\nReplace the shared file in all linked copies\nstowaway link --use-local" + suffix +
		"\nReplace your local file with the shared version\nstowaway link --use-shared" + suffix
}
