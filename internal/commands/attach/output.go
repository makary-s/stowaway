package attach

import (
	"errors"
	"fmt"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/filesystem"
)

func describeFailure(path string, err error) string {
	var failure *storeError
	switch {
	case errors.Is(err, errNotDetached):
		return "This file is not detached. Inspect it with\n" + hints.Status(path)
	case errors.As(err, &failure):
		switch {
		case errors.Is(err, errExcluded):
			return fmt.Sprintf("Excluded from sync in %s. Check the local file with\n%s", failure.store, hints.Status(path))
		case errors.Is(err, filesystem.ErrDifferent):
			return hints.DifferentVersions(path, failure.store)
		}
	case errors.Is(err, errOutsideIgnore):
		return "Outside the ignore rules. Check the project’s ignore patterns before reconnecting."
	case errors.Is(err, errOtherLink):
		return "The link points elsewhere. Check its target before moving it aside."
	}
	return ""
}

func describe(r result) batch.Description {
	if r.outsideIgnore {
		return batch.Description{Title: "Skipped: outside ignore rules", Unchanged: true}
	}
	return batch.Description{Title: "Reattached to " + r.reattachedTo}
}
