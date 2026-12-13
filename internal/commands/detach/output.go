package detach

import (
	"errors"

	"stowaway/internal/commands/internal/batch"
	"stowaway/internal/commands/internal/hints"
)

func describeFailure(path string, err error) string {
	if errors.Is(err, errNotShared) {
		return "This path is not a shared link. Inspect it with\n" + hints.Status(path)
	}
	return ""
}

func describe(store result) batch.Description {
	return batch.Description{Title: "Detached from " + string(store) + " — local copies kept"}
}
