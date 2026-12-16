package execution

import (
	"strings"

	"stowaway/internal/selection"
)

// A bare word in the first position is reserved for commands.
func ExplicitPath(value string) bool {
	return strings.ContainsAny(value, "./") || selection.HasGlob(value)
}
