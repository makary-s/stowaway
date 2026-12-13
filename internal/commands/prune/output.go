package prune

import (
	"errors"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/output"
)

func describe(r result) batch.Description {
	switch r.action {
	case wouldClear:
		return batch.Description{Title: "Would clear records for missing snapshots in " + r.store, Unchanged: true}
	case cleared:
		return batch.Description{Title: "Cleared records for missing snapshots in " + r.store}
	case stillLinked:
		return batch.Description{Title: "Kept: still linked in this working copy", Unchanged: true}
	case wouldDelete:
		return batch.Description{Title: "Would delete snapshots from " + r.store, Unchanged: true}
	case deleted:
		return batch.Description{Title: "Deleted snapshots from " + r.store}
	}
	panic("unknown prune action")
}

func invalidMode() error {
	return errors.New("Choose exactly one of " + output.ErrorCode("--dry-run") + " or " + output.ErrorCode("--dangerous") + ".")
}

func previewNotice() {
	output.Say("Preview only. Check links in other working copies before deleting snapshots.")
}
