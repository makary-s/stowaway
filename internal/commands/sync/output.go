package sync

import (
	"errors"
	"fmt"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/hints"
	"stowaway/internal/commands/internal/output"
)

func describe(r result) batch.Description {
	switch r.action {
	case excluded:
		return batch.Description{Title: "Skipped: excluded from sync", Unchanged: true}
	case detached:
		return batch.Description{Title: "Skipped: detached in this working copy", Hint: "For reconnection options, see\nstowaway attach --help", Unchanged: true}
	case outsideIgnore:
		return batch.Description{Title: "Skipped: outside ignore rules — check the project’s ignore patterns", Unchanged: true}
	case linked:
		return batch.Description{Title: "Linked to " + r.store}
	case alreadyLinked:
		return batch.Description{Title: "Already linked to " + r.store, Unchanged: true}
	case redirected:
		return batch.Description{Title: "Redirected external links to " + r.store}
	case replaced:
		return batch.Description{Title: "Replaced local files with links to " + r.store}
	}
	panic("unknown sync action")
}

func failureText(store, retryStore string) batch.FailureText {
	return func(_ string, err error) string {
		var owner otherStore
		var snapshot localConflict
		switch {
		case errors.As(err, &owner):
			return fmt.Sprintf("Already linked to %s. For switching options, see\nstowaway storage switch --help", string(owner))
		case errors.Is(err, errBrokenLink):
			return "Broken symlink. Repair the target or move the link aside, then retry."
		case errors.Is(err, errExternalLink):
			return fmt.Sprintf("External symlink. Check its target first. %s redirects the link to %s and leaves the target intact.", output.ErrorCode("--force"), store)
		case errors.As(err, &snapshot):
			restore := hints.Sync("To restore it, move the local file aside and run", retryStore)
			return fmt.Sprintf("Local file kept. Compare it with the shared file in %s:\n%s\n%s\nWarning: %s can discard local edits throughout this directory.", store, output.ShortPath(string(snapshot)), restore, output.ErrorCode("sync --force"))
		}
		return ""
	}
}
