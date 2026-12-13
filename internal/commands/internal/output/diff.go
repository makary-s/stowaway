package output

import (
	"fmt"
	"os"
	"strings"
)

// UnifiedDiff preserves the original patch for pipes. Keep control sequences
// from local configuration files out of the interactive terminal.
func UnifiedDiff(patch string) {
	if !Interactive() {
		fmt.Fprint(os.Stdout, patch)
		return
	}
	patch = strings.NewReplacer("\x1b", "\\x1b", "\r", "\\r", "\a", "\\a", "\b", "\\b").Replace(patch)
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "+"):
			Say(styled(os.Stdout, successStyle, line))
		case strings.HasPrefix(line, "-"):
			Say(styled(os.Stdout, failureStyle, line))
		default:
			Say(line)
		}
	}
}
