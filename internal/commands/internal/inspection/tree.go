package inspection

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"stowaway/internal/commands/internal/output"
	"stowaway/internal/filesystem"
)

type TreeComparison struct {
	Summary, BeforeVersion, AfterVersion string
	BeforeHasSymlinks                    bool
}

// CompareTrees describes changes from before to after, including empty paths.
func CompareTrees(policy filesystem.PathPolicy, beforePath, afterPath string) (TreeComparison, error) {
	left, beforeVersion, err := policy.TreeEntries(beforePath)
	if err != nil {
		return TreeComparison{}, err
	}
	right, afterVersion, err := policy.TreeEntries(afterPath)
	if err != nil {
		return TreeComparison{}, err
	}
	result := TreeComparison{BeforeVersion: beforeVersion, AfterVersion: afterVersion}
	keys := slices.Collect(maps.Keys(left))
	for key := range right {
		if _, ok := left[key]; !ok {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	var out strings.Builder
	for _, key := range keys {
		before, was := left[key]
		after, now := right[key]
		if before.Mode&os.ModeSymlink != 0 {
			result.BeforeHasSymlinks = true
		}
		if before == after && was == now {
			continue
		}
		if (was && before.Mode.IsDir()) || (now && after.Mode.IsDir()) {
			if key == "" {
				key = "."
			}
			key += "/"
		}
		path := output.Arg(key)
		switch {
		case !was:
			fmt.Fprintf(&out, "+ %s · Added\n", path)
		case !now:
			fmt.Fprintf(&out, "- %s · Removed\n", path)
		case before.Mode.Type() != after.Mode.Type():
			fmt.Fprintf(&out, "~ %s · Type changed\n", path)
		default:
			if before.Digest != after.Digest {
				fmt.Fprintf(&out, "~ %s · Modified\n", path)
			}
			if before.Mode != after.Mode {
				fmt.Fprintf(&out, "~ %s · Mode %04o → %04o\n", path, before.Mode.Perm(), after.Mode.Perm())
			}
		}
	}
	result.Summary = out.String()
	return result, nil
}
