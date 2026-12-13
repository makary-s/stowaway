package remove

import (
	"errors"
	"fmt"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/hints"
)

func failureText(store string) batch.FailureText {
	return func(path string, err error) string {
		var copyErr *privateCopyError
		switch {
		case errors.Is(err, errMissingSnapshot):
			return fmt.Sprintf("No shared file in %s. Check the path and store with\n%s", store, hints.Status(path))
		case errors.Is(err, errLinkChanged):
			return "Link changed. Before removing it, run\nstowaway status"
		case errors.As(err, &copyErr):
			return fmt.Sprintf("Could not make a private copy. %v\nBefore editing, run\nstowaway status", err)
		}
		return ""
	}
}

func describe(r result) batch.Description {
	if r.owner == r.store {
		return batch.Description{Title: "Private here · sync stopped in " + r.store + " · other links kept"}
	}
	title := "Excluded from sync in " + r.store
	if r.alreadyRemoved {
		title = "Already excluded from sync in " + r.store
	}
	if r.owner != "" {
		title += " — edits here still shared with " + r.owner
	} else {
		title += " — local path unchanged"
	}
	return batch.Description{Title: title, Unchanged: r.alreadyRemoved}
}
